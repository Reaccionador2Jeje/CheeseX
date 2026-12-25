# Panel Docker de CheeseX Node

En Linux utiliza Node.js 22 o 24, Docker Engine con Compose v2 y Git. Trabaja desde la raíz del repositorio con tu cuenta habitual. El panel necesita permiso para usar Docker. No uses sudo para iniciar el panel.

## Modo local

    node deploy/docker/provider.mjs deploy/docker/atdev.json

Abre http://127.0.0.1:9782/ desde la ThinkPad y escribe el token temporal de la terminal. El token cambia al reiniciar. Para usar el panel desde otro equipo, utiliza un túnel SSH local al puerto 9782 manteniendo el mismo puerto de origen. No publiques el socket de Docker.

Revisa atdev.json antes de desplegar. Cada fila selecciona un repositorio público de Reaccionador2Jeje con Dockerfile en la raíz y un commit completo, o una imagen conocida. Para cambiar versiones edita el inventario en el proveedor y reinicia el proceso. Evita imágenes con etiquetas mutables. La construcción descarga el código desde GitHub y se ejecuta con los recursos disponibles del host. Los límites de CPU y memoria se aplican al contenedor de ejecución. No hay aislamiento para repositorios hostiles, almacenamiento persistente configurado, secretos de aplicación ni reserva previa del scheduler. Usa solo fuentes de confianza.

Elige Desplegar y luego Comprobar. El estado refleja la última operación. Revisa los registros con docker compose -p cheesex-provider logs --tail 100 memer o con docker logs sobre el ID que indica docker ps. Detener conserva el contenedor. El proyecto Compose cheesex-provider es independiente de cheesex-local. Al cerrar el panel los contenedores pueden seguir funcionando.

## Panel remoto opcional

El operador debe verificar la cuenta y el Worker cheesex-control-plane de wrangler.jsonc, la base D1 existente con la tabla providers, los bindings de CXVI y los secretos HOSTING_TOKEN y ENROLLMENT_TOKEN. No sustituyas los secretos existentes. Desde cloudflare/worker en la cuenta correcta, aplica el SQL aditivo y publica la versión revisada del Worker con sus demás módulos.

    npx wrangler d1 execute cheesex-control-plane --remote --file=docker.sql
    npx wrangler deploy

Cierra el panel local antes de usar connect porque ambos escuchan en 9782. Desde la raíz con Go actualizado compila el agente. Para el primer registro introduce el secreto de inscripción en Bash. Si ya existe provider.json omite read y export.

    go build -mod=mod -o ./cheesex-node ./cmd/cheesex-node
    read -rsp 'Inscripción: ' CHEESEX_ENROLLMENT_TOKEN
    export CHEESEX_ENROLLMENT_TOKEN
    ./cheesex-node connect --name ThinkPad --docker deploy/docker/atdev.json

Utiliza --control-plane https://tu-worker si difiere del predeterminado. El agente lee las credenciales del proveedor guardadas y las pasa al proceso auxiliar por entrada estándar. Para administrar desde el panel remoto abre /docker y usa HOSTING_TOKEN. El operador con ese token controla todos los proveedores inscritos con Docker habilitado. No compartas ese token ni el archivo provider.json.

El proveedor consulta la cola cada 10 segundos. Una operación pendiente por proveedor, expiración de 15 minutos y reintento si se pierde el acuse. Las órdenes se limitan al inventario local. El panel indica desconexión tras 90 segundos. La cola docker_nodes es independiente de hosting_deployments y las reservas D1. La app permanece en loopback en la ThinkPad. El panel remoto no publica puertos.

## Pruebas

    cd deploy/docker
    node --test *.test.mjs

Las pruebas usan Node 24 con SQLite en memoria y un doble de Docker. El workflow verifica Compose por separado con Nginx.
