# CXVI Distributed Linux Execution

CXVI can dispatch an allowlisted Linux tower profile to an enrolled Linux CheeseX Node. The provider agent claims the job, runs the container locally through Docker Engine, and reports the container ID and lifecycle result to the Control Plane.

## Deploy the Control Plane changes

From the repository root:

```bash
cd cloudflare/worker
npx wrangler d1 migrations apply cheesex-control-plane --remote
export CXVI_TOKEN="$(openssl rand -hex 32)"
printf '%s' "$CXVI_TOKEN" | npx wrangler secret put CXVI_TOKEN
printf 'Save this token privately: %s\\n' "$CXVI_TOKEN"
npx wrangler deploy
```

Set `CXVI_TOKEN` to a new, private, high-entropy token. Keep it separate from `SCHEDULER_TOKEN`, `HOSTING_TOKEN`, and provider tokens. Do not commit it.

Migration `0006_cxvi_linux_jobs.sql` creates the durable provider job queue. The same migration has been applied to the configured CheeseX Control Plane D1 database.

## Provider requirements

- The provider must be enrolled and online in CheeseX.
- The provider platform must be Linux.
- Docker Engine must be installed, running, and accessible to the user running `cheesex-node connect`.
- The host must have outbound network access so Docker can pull the selected official image.
- The provider agent polls the queue after each heartbeat (30 seconds by default).

Start or enroll a Linux provider:

```bash
cheesex-node connect --name "Linux provider" --enrollment-token "$CHEESEX_ENROLLMENT_TOKEN"
```

The provider agent stores its credentials in the normal private CheeseX provider configuration. It does not need the CXVI administrator token.

## Dispatch a tower

The Control Plane chooses an online Linux provider with enough available CPU and memory, accounting for existing scheduler reservations and active CXVI Linux jobs.

```bash
curl -fsS -X POST "https://cheesex-control-plane.cristopheriguaran-7.workers.dev/v1/cxvi/linux/jobs" \
  -H "Authorization: Bearer $CXVI_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "tower_id": "123e4567-e89b-12d3-a456-426614174000",
    "distro": "ubuntu",
    "cpu_milli": 1000,
    "memory_mib": 1024
  }'
```

Supported distro IDs: `ubuntu`, `debian`, `alpine`, `fedora`, `arch`. The Control Plane resolves the image itself; callers cannot supply arbitrary Docker images.

The response contains the job ID and selected provider ID. The provider claims and executes it asynchronously.

## Inspect a job

```bash
curl -fsS "https://cheesex-control-plane.cristopheriguaran-7.workers.dev/v1/cxvi/linux/jobs/JOB_ID" \
  -H "Authorization: Bearer $CXVI_TOKEN"
```

Job states: `queued`, `claimed`, `running`, `succeeded`, `failed`.

A `succeeded` job means the Docker container was created and started; it does not mean a user application inside it has completed. The container remains running on the selected provider.

## Runtime boundaries

The provider container is isolated with CPU and memory limits, a PID limit, dropped Linux capabilities, `no-new-privileges`, a temporary `/tmp`, and no published host ports. Docker's default bridge network is used so the distribution can access package repositories. No SSH daemon, interactive terminal, public port mapping, or remote shell is enabled by this job runner.

The queue is separate from the Neon CXVI tower registry at this stage. A tower must be dispatched through the Control Plane endpoint above; synchronizing job status back into the Neon tower row and routing the existing local tower API through this distributed scheduler are follow-up integration work.
