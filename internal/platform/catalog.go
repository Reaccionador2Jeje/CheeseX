package platform

type Service struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Resources   []string `json:"resources"`
	Stage       string   `json:"stage"`
}

func Catalog() []Service {
	return []Service{
		{ID:"containers", Name:"CheeseX Containers", Description:"Deploy isolated Docker container workloads across enrolled provider nodes.", Resources:[]string{"cpu","memory","network"}, Stage:"foundation"},
		{ID:"compute", Name:"CheeseX Compute", Description:"Allocate CPU and memory capacity for general-purpose server workloads.", Resources:[]string{"cpu","memory"}, Stage:"foundation"},
		{ID:"storage", Name:"CheeseX Storage", Description:"Opt-in Garage storage pools with trusted provider membership, zone-aware replication and operator-reviewed layouts.", Resources:[]string{"disk","network"}, Stage:"foundation"},
		{ID:"databases", Name:"CheeseX Database", Description:"Managed database services placed near compute workloads.", Resources:[]string{"cpu","memory","disk"}, Stage:"planned"},
		{ID:"hosting", Name:"CheeseX Hosting", Description:"Host web applications and websites on the distributed node network.", Resources:[]string{"cpu","memory","disk","network"}, Stage:"planned"},
		{ID:"networks", Name:"CheeseX Networks", Description:"Private service networks and secure service-to-service connectivity.", Resources:[]string{"network"}, Stage:"planned"},
		{ID:"clusters", Name:"CheeseX Clusters", Description:"Coordinate multiple nodes for distributed applications and resilient services.", Resources:[]string{"cpu","memory","network"}, Stage:"planned"},
	}
}
