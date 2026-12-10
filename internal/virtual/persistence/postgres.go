package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/virtual/towers"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound = errors.New("virtual tower not found")
	ErrConflict = errors.New("virtual tower conflict")
)

type Postgres struct { pool *pgxpool.Pool }

func Open(ctx context.Context, databaseURL string) (*Postgres, error) {
	if strings.TrimSpace(databaseURL) == "" { return nil, errors.New("DATABASE_URL is required") }
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil { return nil, fmt.Errorf("parse CXVI database URL: %w", err) }
	cfg.MaxConns = 8
	cfg.MinConns = 0
	cfg.MaxConnLifetime = 30 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil { return nil, fmt.Errorf("connect to CXVI PostgreSQL: %w", err) }
	if err := pool.Ping(ctx); err != nil { pool.Close(); return nil, fmt.Errorf("ping CXVI PostgreSQL: %w", err) }
	return &Postgres{pool: pool}, nil
}

func (p *Postgres) Close() { if p != nil && p.pool != nil { p.pool.Close() } }

func (p *Postgres) CreateTower(ctx context.Context, tower towers.Tower, actor string) (towers.Tower, error) {
	if strings.TrimSpace(tower.ID) == "" { tower.ID = "pending" } // The database assigns the permanent UUID.
	if err := tower.Validate(); err != nil { return towers.Tower{}, err }
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return towers.Tower{}, err }
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `
		INSERT INTO cxvi_towers (name, mode, status, owner_service_id, capacity_cpu_milli, capacity_memory_mib)
		VALUES ($1,$2,$3,NULLIF($4,''),$5,$6)
		RETURNING id::text
	`, tower.Name, string(tower.Mode), string(tower.Status), tower.OwnerServiceID, tower.Capacity.CPUMilli, tower.Capacity.MemoryMiB).Scan(&tower.ID)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") { return towers.Tower{}, fmt.Errorf("%w: tower name already exists", ErrConflict) }
		return towers.Tower{}, err
	}
	for _, member := range tower.Members {
		if _, err = tx.Exec(ctx, "INSERT INTO cxvi_tower_members (tower_id,node_id,zone) VALUES ($1,$2,NULLIF($3,''))", tower.ID, member.NodeID, member.Zone); err != nil { return towers.Tower{}, err }
	}
	for _, allocation := range tower.Allocations {
		if _, err = tx.Exec(ctx, "INSERT INTO cxvi_tower_allocations (tower_id,service_id,cpu_milli,memory_mib) VALUES ($1,$2,$3,$4)", tower.ID, allocation.ServiceID, allocation.Resources.CPUMilli, allocation.Resources.MemoryMiB); err != nil { return towers.Tower{}, err }
	}
	if _, err = tx.Exec(ctx, "INSERT INTO cxvi_tower_events (tower_id,event_type,actor_service_id,details) VALUES ($1,'tower.created',NULLIF($2,''),jsonb_build_object('mode',$3))", tower.ID, actor, string(tower.Mode)); err != nil { return towers.Tower{}, err }
	if err = tx.Commit(ctx); err != nil { return towers.Tower{}, err }
	return p.GetTower(ctx, tower.ID)
}

func (p *Postgres) ListTowers(ctx context.Context) ([]towers.Tower, error) {
	rows, err := p.pool.Query(ctx, `SELECT id::text,name,mode,status,COALESCE(owner_service_id,''),capacity_cpu_milli,capacity_memory_mib FROM cxvi_towers ORDER BY created_at DESC`)
	if err != nil { return nil, err }
	defer rows.Close()
	result := make([]towers.Tower, 0)
	for rows.Next() {
		var t towers.Tower
		if err := rows.Scan(&t.ID,&t.Name,&t.Mode,&t.Status,&t.OwnerServiceID,&t.Capacity.CPUMilli,&t.Capacity.MemoryMiB); err != nil { return nil, err }
		result = append(result,t)
	}
	if err := rows.Err(); err != nil { return nil, err }
	for i := range result { if err := p.loadChildren(ctx,&result[i]); err != nil { return nil, err } }
	return result,nil
}

func (p *Postgres) GetTower(ctx context.Context, id string) (towers.Tower,error) {
	var t towers.Tower
	err := p.pool.QueryRow(ctx,`SELECT id::text,name,mode,status,COALESCE(owner_service_id,''),capacity_cpu_milli,capacity_memory_mib FROM cxvi_towers WHERE id=$1`,id).
		Scan(&t.ID,&t.Name,&t.Mode,&t.Status,&t.OwnerServiceID,&t.Capacity.CPUMilli,&t.Capacity.MemoryMiB)
	if errors.Is(err,pgx.ErrNoRows) { return towers.Tower{},ErrNotFound }
	if err != nil { return towers.Tower{},err }
	if err := p.loadChildren(ctx,&t); err != nil { return towers.Tower{},err }
	return t,nil
}

func (p *Postgres) loadChildren(ctx context.Context, t *towers.Tower) error {
	rows,err:=p.pool.Query(ctx,"SELECT node_id,COALESCE(zone,'') FROM cxvi_tower_members WHERE tower_id=$1 ORDER BY node_id",t.ID)
	if err!=nil{return err}
	for rows.Next(){var m towers.Member;if err:=rows.Scan(&m.NodeID,&m.Zone);err!=nil{rows.Close();return err};t.Members=append(t.Members,m)}
	if err:=rows.Err();err!=nil{rows.Close();return err};rows.Close()
	rows,err=p.pool.Query(ctx,"SELECT service_id,cpu_milli,memory_mib FROM cxvi_tower_allocations WHERE tower_id=$1 ORDER BY service_id",t.ID)
	if err!=nil{return err}
	defer rows.Close()
	for rows.Next(){var a towers.Allocation;if err:=rows.Scan(&a.ServiceID,&a.Resources.CPUMilli,&a.Resources.MemoryMiB);err!=nil{return err};t.Allocations=append(t.Allocations,a)}
	if err:=rows.Err();err!=nil{return err}; rows.Close()
	return p.pool.QueryRow(ctx, `SELECT COALESCE(linux_distro,''),COALESCE(linux_version,''),COALESCE(linux_image,''),linux_status,COALESCE(linux_container_id,'') FROM cxvi_towers WHERE id=$1`,t.ID).Scan(&t.LinuxDistro,&t.LinuxVersion,&t.LinuxImage,&t.LinuxStatus,&t.LinuxContainerID)
}


func (p *Postgres) SelectLinux(ctx context.Context, towerID, distroID string, actor string) (towers.Tower,error) {
 distro,err:=towers.ResolveLinuxDistro(distroID); if err!=nil{return towers.Tower{},err}
 tx,err:=p.pool.BeginTx(ctx,pgx.TxOptions{}); if err!=nil{return towers.Tower{},err}; defer tx.Rollback(ctx)
 var status string
 err=tx.QueryRow(ctx,`SELECT status FROM cxvi_towers WHERE id=$1 FOR UPDATE`,towerID).Scan(&status)
 if errors.Is(err,pgx.ErrNoRows){return towers.Tower{},ErrNotFound}; if err!=nil{return towers.Tower{},err}
 if status=="deleting"{return towers.Tower{},fmt.Errorf("%w: tower is deleting",ErrConflict)}
 _,err=tx.Exec(ctx,`UPDATE cxvi_towers SET linux_distro=$2,linux_version=$3,linux_image=$4,linux_status='selected',linux_container_id=NULL,updated_at=now() WHERE id=$1`,towerID,distro.ID,distro.Version,distro.Image)
 if err!=nil{return towers.Tower{},err}
 _,err=tx.Exec(ctx,`INSERT INTO cxvi_tower_events (tower_id,event_type,actor_service_id,details) VALUES ($1,'linux.distro.selected',NULLIF($2,''),jsonb_build_object('distro',$3,'version',$4,'image',$5))`,towerID,actor,distro.ID,distro.Version,distro.Image)
 if err!=nil{return towers.Tower{},err}
 if err=tx.Commit(ctx);err!=nil{return towers.Tower{},err}
 return p.GetTower(ctx,towerID)
}


func (p *Postgres) SetLinuxRuntime(ctx context.Context,towerID string,status towers.LinuxStatus,containerID,actor string) (towers.Tower,error) {
	switch status { case towers.LinuxSelected,towers.LinuxQueued,towers.LinuxRunning,towers.LinuxStopped,towers.LinuxFailed: default:return towers.Tower{},fmt.Errorf("%w: invalid Linux runtime status",towers.ErrInvalidTower) }
	tx,err:=p.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return towers.Tower{},err};defer tx.Rollback(ctx)
	var distro string
	err=tx.QueryRow(ctx,`SELECT COALESCE(linux_distro,'') FROM cxvi_towers WHERE id=$1 FOR UPDATE`,towerID).Scan(&distro)
	if errors.Is(err,pgx.ErrNoRows){return towers.Tower{},ErrNotFound};if err!=nil{return towers.Tower{},err}
	if distro==""{return towers.Tower{},fmt.Errorf("%w: select a Linux distribution first",ErrConflict)}
	_,err=tx.Exec(ctx,`UPDATE cxvi_towers SET linux_status=$2,linux_container_id=NULLIF($3,''),updated_at=now() WHERE id=$1`,towerID,string(status),containerID)
	if err!=nil{return towers.Tower{},err}
	_,err=tx.Exec(ctx,`INSERT INTO cxvi_tower_events (tower_id,event_type,actor_service_id,details) VALUES ($1,'linux.runtime.updated',NULLIF($2,''),jsonb_build_object('status',$3,'container_id',NULLIF($4,'')))`,towerID,actor,string(status),containerID)
	if err!=nil{return towers.Tower{},err}
	if err=tx.Commit(ctx);err!=nil{return towers.Tower{},err}
	return p.GetTower(ctx,towerID)
}

func (p *Postgres) Allocate(ctx context.Context, towerID string, allocation towers.Allocation, actor string) (towers.Tower,error) {
	tx,err:=p.pool.BeginTx(ctx,pgx.TxOptions{})
	if err!=nil{return towers.Tower{},err}
	defer tx.Rollback(ctx)
	var t towers.Tower
	err=tx.QueryRow(ctx,`SELECT id::text,name,mode,status,COALESCE(owner_service_id,''),capacity_cpu_milli,capacity_memory_mib FROM cxvi_towers WHERE id=$1 FOR UPDATE`,towerID).
		Scan(&t.ID,&t.Name,&t.Mode,&t.Status,&t.OwnerServiceID,&t.Capacity.CPUMilli,&t.Capacity.MemoryMiB)
	if errors.Is(err,pgx.ErrNoRows){return towers.Tower{},ErrNotFound};if err!=nil{return towers.Tower{},err}
	rows,err:=tx.Query(ctx,"SELECT service_id,cpu_milli,memory_mib FROM cxvi_tower_allocations WHERE tower_id=$1",towerID)
	if err!=nil{return towers.Tower{},err}
	for rows.Next(){var a towers.Allocation;if err:=rows.Scan(&a.ServiceID,&a.Resources.CPUMilli,&a.Resources.MemoryMiB);err!=nil{rows.Close();return towers.Tower{},err};t.Allocations=append(t.Allocations,a)}
	if err:=rows.Err();err!=nil{rows.Close();return towers.Tower{},err};rows.Close()
	if t.Status==towers.StatusDeleting{return towers.Tower{},fmt.Errorf("%w: tower is deleting",ErrConflict)}
	if err:=t.CanAllocate(allocation.ServiceID,allocation.Resources);err!=nil{return towers.Tower{},err}
	_,err=tx.Exec(ctx,"INSERT INTO cxvi_tower_allocations (tower_id,service_id,cpu_milli,memory_mib) VALUES ($1,$2,$3,$4)",towerID,allocation.ServiceID,allocation.Resources.CPUMilli,allocation.Resources.MemoryMiB)
	if err!=nil { if strings.Contains(strings.ToLower(err.Error()),"unique"){return towers.Tower{},fmt.Errorf("%w: service already allocated",ErrConflict)};return towers.Tower{},err }
	_,err=tx.Exec(ctx,"INSERT INTO cxvi_tower_events (tower_id,event_type,actor_service_id,details) VALUES ($1,'allocation.created',NULLIF($2,''),jsonb_build_object('service_id',$3,'cpu_milli',$4,'memory_mib',$5))",towerID,actor,allocation.ServiceID,allocation.Resources.CPUMilli,allocation.Resources.MemoryMiB)
	if err!=nil{return towers.Tower{},err}
	if err=tx.Commit(ctx);err!=nil{return towers.Tower{},err}
	return p.GetTower(ctx,towerID)
}
