# CheeseX local Docker provider

Run from deploy/docker with Node 20+, a local Docker context and current Docker Compose v2. Use an account already authorized to manage Docker. Only deploy trusted images. This command controls the selected Docker daemon and is separate from the Go agent, Garage and D1 reservations.

    node --test docker.test.mjs
    node docker.mjs plan apps.json
    node docker.mjs check apps.json
    node docker.mjs up apps.json
    curl -f http://127.0.0.1:9080/
    node docker.mjs status apps.json
    node docker.mjs logs apps.json demo
    node docker.mjs stop apps.json demo
    node docker.mjs up apps.json demo

Maintain one inventory for the dedicated Compose project cheesex-local. Add an object per app with a unique lowercase name, tagged local or registry image (prefer immutable digest), loopback host port, container target port, cpu in cores and ram in MiB. Build your own image first with docker build -t atdev/myapp:v1 /path/to/repo. The app must listen on all container interfaces and work without Linux capabilities. Each service has a separate bridge with outbound connectivity. Limits are per container, not capacity reservations.

Use pull then up for registry updates. To roll back, restore a previous digest and run up. Check HTTP separately because containers without health checks only need to be running for up to succeed. Use stop for temporary shutdown. The down command removes all containers and networks in this project including orphan services. Writable container layers are disposable. Use stateless apps only. No public ingress, persistent storage, secret injection or remote execution is configured.
