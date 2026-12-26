---
title: 'Inicio rápido'
weight: 10
slug: quick-start
source_hash: 41385600a792bab695279d4bc236f052f08d0d17d9ee54b4dfc702a0c52d9b2a
---

{{< toc >}}

Instala el servidor de Procy (`rportd`) en tu propia máquina y conecta un primer cliente (`rport`) a mano. Esta página
es para el autoalojamiento. Si prefieres no administrar un servidor, usa Procy alojado: nosotros lo gestionamos por ti
en [procy.sh](https://procy.sh), y empiezas [registrándote](/docs/hosted/getting-started/).

Hacerlo una vez a mano muestra lo que ocurre entre bastidores. Más adelante, normalmente añadirás clientes con el
[emparejamiento](/docs/devices/client-pairing/) desde la interfaz web.

![Inicio rápido: instala el servidor, inícialo y copia la huella digital, conecta un cliente y luego conéctate por SSH a
través del túnel](/docs/images/procy-quick-start.svg)

## Obtener los binarios {#get-the-binaries}

Descárgalos de la [última versión](https://github.com/pohcee/procy-server/releases/latest):

* el servidor: `rportd_<version>_linux_x86_64.tar.gz`;
* el cliente: archivos `tar.gz` para Linux, macOS y FreeBSD en muchas arquitecturas, un `zip` y un `msi` para Windows, y paquetes DEB y RPM.

Para compilar desde el código fuente, ejecuta `make build`; los binarios `rport` y `rportd` aparecen en el directorio actual.

Los comandos siguientes consultan primero la última versión:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
```

## Probarlo sin instalarlo {#try-it-without-installing}

Para ver Procy en funcionamiento, ejecuta el servidor desde cualquier cuenta sin privilegios:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz rportd
KEY=$(openssl rand -hex 18)
CLIENT_PASSWORD=$(openssl rand -hex 12)
./rportd --log-level info --data-dir /var/tmp/ --key $KEY --auth client1:$CLIENT_PASSWORD
```

`rportd` escucha a los clientes en el puerto 8080 y escribe su huella digital en `/var/tmp/rportd-fingerprint.txt`. Los
clientes usan la huella digital para comprobar que hablan con tu servidor.

En otra máquina, conecta un cliente y asigna el puerto 2222 del servidor al puerto 22 del cliente:

```shell
./rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> <SERVER_IP>:8080 2222:22
```

Ahora `ssh -p 2222 <SERVER_IP>` te lleva al cliente. Si omites el puerto del servidor (`./rport ... 22`), el servidor
elige uno libre. `./rportd --help` y `./rport --help` enumeran todas las opciones.

## Instalar el servidor {#install-the-server}

Usa una máquina en internet, a ser posible con un nombre DNS. A continuación la llamamos `procy.example.com`.

{{< hint type=caution >}}
**No ejecutes el servidor como root.** No necesita derechos de root, y `rportd` se niega a arrancar como root salvo que
definas `allow_root`. Usa un usuario sin privilegios, normalmente `rport`.
{{< /hint >}}

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rportd_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rportd
sudo useradd -d /var/lib/rport -m -U -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rportd_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rportd.example.conf
sudo cp /etc/rport/rportd.example.conf /etc/rport/rportd.conf
```

### Definir tus propios secretos {#set-your-own-secrets}

`rportd` se niega a arrancar con los marcadores de posición y los valores de ejemplo de `rportd.example.conf`
(`<YOUR_SEED>`, `<YOUR_SECRET>`, `admin:foobaz`, `clientAuth1:1234`). Abre `/etc/rport/rportd.conf` y define:

* `key_seed` en `[server]`: una cadena aleatoria de la que se deriva el par de claves del servidor. Los clientes fijan
  la huella digital resultante, así que consérvala y no la cambies nunca.
* Las credenciales de los clientes en `[server]`, por ejemplo `auth = "client1:<a strong password>"`. Para tener una
  credencial por cliente, consulta [autenticación de clientes](/docs/self-hosting/client-authentication/).
* Las credenciales de la API en `[api]`, por ejemplo `auth = "admin:<a strong password>"`. La configuración de ejemplo
  activa la API en el puerto 3000, y `rportd` no la inicia sin autenticación. Para varios usuarios, consulta
  [autenticación de la API](/docs/api-and-cli/api-authentication/).

Para definir `key_seed` desde la línea de comandos:

```shell
KEY_SEED=$(openssl rand -hex 18)
sudo sed -i "s/key_seed = .*/key_seed = \"${KEY_SEED}\"/g" /etc/rport/rportd.conf
```

Deja `jwt_secret` vacío: `rportd` genera uno en el primer arranque y lo guarda como `rportd-jwt-secret.txt` en el
directorio de datos, de modo que las sesiones iniciadas sobreviven a los reinicios.

### Comprobar que arranca {#check-that-it-starts}

Inicia el servidor en primer plano como el usuario `rport`:

```shell
sudo -u rport rportd -c /etc/rport/rportd.conf --log-level info
```

Sigue el registro con `tail -f /var/log/rport/rportd.log` y copia la huella digital de `/var/lib/rport/rportd-fingerprint.txt`: tus clientes la necesitan.

### Ejecutarlo con systemd {#run-it-with-systemd}

Detén `rportd` y regístralo como servicio:

```shell
sudo rportd --service install --service-user rport --config /etc/rport/rportd.conf
sudo systemctl enable --now rportd
```

Esto crea `/etc/systemd/system/rportd.service`.

{{< hint type=note title="¿La conexión va cifrada?" >}}
Siempre. Los clientes se comunican con el servidor por SSH dentro de HTTP, usando el par de claves ECDSA del servidor.
La huella digital garantiza que un cliente solo se conecta a tu servidor: sin ella, un intermediario podría hacerse
pasar por tu servidor y apoderarse de tus túneles. Pon delante un proxy inverso TLS para tener SSH sobre HTTPS.
{{< /hint >}}

## Conectar un cliente {#connect-a-client}

### Probarlo en la línea de comandos {#try-it-on-the-command-line}

En el cliente, aquí `client1.example.com`, instala el binario:

```shell
curl -LO "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_linux_x86_64.tar.gz"
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
```

Reenvía el puerto 2222 de `procy.example.com` al puerto 22 del cliente:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> --data-dir=/tmp \
  procy.example.com:8080 2222:0.0.0.0:22
```

El registro del servidor muestra el nuevo túnel. `ssh -p 2222 procy.example.com` te lleva ahora al cliente, aunque esté detrás de un cortafuegos.

### Ejecutar un cliente Linux con systemd {#run-a-linux-client-with-systemd}

```shell
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /usr/local/bin/ rport
sudo useradd -d /var/lib/rport -U -m -r -s /bin/false rport
sudo mkdir /etc/rport/ /var/log/rport/
sudo chown rport /var/log/rport/
sudo tar vxzf rport_${VERSION}_linux_x86_64.tar.gz -C /etc/rport/ rport.example.conf
sudo cp /etc/rport/rport.example.conf /etc/rport/rport.conf
sudo rport --service install --service-user rport --config /etc/rport/rport.conf
```

Edita `/etc/rport/rport.conf`. Una configuración mínima:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['2222:22']
```

`remotes` configura un túnel permanente: el puerto 22 del cliente pasa a ser el puerto 2222 del servidor. Omítelo para
conectarte sin túnel y abrir túneles [bajo demanda](/docs/remote-access/on-demand-tunnels/).

```shell
sudo systemctl enable --now rport
```

### Ejecutar un cliente Windows {#run-a-windows-client}

Descarga `rport_<version>_windows_x86_64.zip` de la [última
versión](https://github.com/pohcee/procy-server/releases/latest) y extráelo en `C:\Program Files\rport`. Cambia el
nombre de `rport.example.conf` a `rport.conf` y edítalo:

```text
[client]
server = "procy.example.com:8080"
fingerprint = "<FINGERPRINT>"
auth = "client1:<CLIENT_PASSWORD>"
remotes = ['3300:3389']
```

Esto deja disponible el puerto 3389 (Escritorio remoto) del cliente en el puerto 3300 del servidor. Pruébalo desde un
símbolo del sistema con derechos de administrador:

```shell
cd "C:\Program Files\rport"
rport.exe -c rport.conf
```

Si no hay errores, prueba una conexión de Escritorio remoto a `procy.example.com:3300`. Después detén el cliente con
CTRL-C, y regístralo e inícialo como servicio:

```shell
rport.exe --service install -c rport.conf
sc start rport
```

El servicio se inicia al arrancar el sistema. Para cambiarlo, ejecuta `sc config rport start=disabled`.

### Otros sistemas {#other-systems}

[Instalar y ejecutar un cliente](/docs/devices/install-and-run-a-client/) trata macOS y los demás instaladores.

## Archivos de configuración {#configuration-files}

Ambos programas leen el archivo de configuración indicado con `--config` (o `-c`). Los ejemplos comentados
[`rportd.example.conf`](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) y
[`rport.example.conf`](https://github.com/pohcee/procy-server/blob/main/rport.example.conf) están en los archivos de la
versión y enumeran todos los ajustes. Las opciones de la línea de comandos y las variables de entorno tienen prioridad
sobre el archivo de configuración.

## Actualizaciones {#upgrades}

Detén `rportd`, copia el directorio de datos (`/var/lib/rport`) a un lugar seguro, instala la nueva versión y vuelve a
iniciarlo. Migra sus bases de datos al arrancar. En Postgres, sigue en su lugar [las actualizaciones de
Postgres](/docs/self-hosting/postgres/#upgrades).

### Volver de la 0.38 a la 0.37 {#going-back-from-038-to-037}

La 0.37 no arranca con bases de datos que la 0.38 ha migrado. Con la 0.38 todavía instalada, detén el servidor, copia el
directorio de datos y devuelve las bases de datos a la 0.37:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.37
```

Después instala la 0.37 e iníciala. Las [grabaciones de
escritorio](/docs/remote-access/session-recording/#remote-desktops) desaparecen de `recordings.db`, igual que el ajuste
de escritorios; las grabaciones de terminales se mantienen. Sus imágenes se quedan en `desktop-recordings` en el
directorio de datos (o en el `desktop_directory` que hayas definido): elimina ese directorio para eliminarlas. La 0.37
abre los escritorios remotos sin grabarlos.

Las aprobaciones de [escritorio remoto grabado](/docs/remote-access/access-requests/#recorded-remote-desktop-only) o de
ambos terminan, y sus solicitudes se cancelan. Un grupo de dispositivos que permitía escritorios grabados, o ambos, pasa
a permitir solo terminales grabados, el ajuste más restrictivo que conoce la 0.37; en una organización con un grupo solo
de escritorios grabados, también terminan las aprobaciones del dispositivo y las de terminal grabado, y sus solicitudes
se cancelan, para que ninguna permita un terminal donde solo se permitía un escritorio. Habrá que volver a solicitarlas.

### Volver de la 0.36 a la 0.35 {#going-back-from-036-to-035}

La 0.35 no arranca con bases de datos que la 0.36 ha migrado. Con la 0.36 todavía instalada, detén el servidor, copia el
directorio de datos como se indica más abajo y devuelve las bases de datos a la 0.35:

```shell
sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Después instala la 0.35 e iníciala. Desaparece lo que solo tiene la 0.36: los dispositivos de entrada y de salida
adicionales de los [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) (cada uno conserva los
primeros), el ajuste de los grupos de dispositivos que exigen [solo terminal
grabado](/docs/remote-access/access-requests/#recorded-terminal-only) y las aprobaciones de ese tipo, y el [acceso de
agentes](/docs/automation/agent-access/). Ninguna aprobación deja pasar más que antes: en una organización donde un
grupo de dispositivos exigía solo terminales grabados, terminan las aprobaciones en curso de un dispositivo, y también
las aprobaciones de los agentes. Habrá que volver a solicitarlas.

Para volver aún más atrás, a la 0.34, devuelve en su lugar las bases de datos a la 0.34, de la misma forma.

### Volver de la 0.35 a la 0.34 {#going-back-from-035-to-034}

La 0.34 no arranca con bases de datos que la 0.35 ha migrado: se detiene con
`failed to open …: failed to migrate DB to the latest version: file does not exist`. Con la 0.35 todavía instalada,
devuélvelas primero:

1. Si `[oidc]` enumera varios proveedores, vuelve a poner la configuración de un solo proveedor, como se describe en
   [volver atrás](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
2. Detén el servidor y copia el directorio de datos:

   ```shell
   sudo systemctl stop rportd
   sudo cp -a /var/lib/rport /var/lib/rport.0.35
   ```

3. Devuelve las bases de datos a la 0.34. Muestra una línea por archivo:

   ```shell
   sudo -u rport rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
   ```

4. Instala la 0.34 e iníciala.

Se conservan los dispositivos, los usuarios y sus sesiones, los grupos de dispositivos y los túneles entre dispositivos.
Desaparece lo que solo tiene la 0.35: las [solicitudes de acceso](/docs/remote-access/access-requests/) y sus ajustes, y
los inicios de sesión con los demás proveedores. La 0.34 no graba terminales: `recordings.db` y `recording-modes.json`
se quedan en el directorio de datos, sin usar, y una organización que exige grabación obtiene terminales sin ella.

Para volver a avanzar, instala la 0.35 e iníciala. Vuelve a migrar las bases de datos, y las grabaciones vuelven. Configura de nuevo las solicitudes de acceso.

## Siguientes pasos {#next-steps}

* Instala la [interfaz web](/docs/self-hosting/web-ui/) y [activa HTTPS](/docs/self-hosting/securing-rportd-with-https/).
* Lee cómo [proteger el servidor](/docs/self-hosting/securing-the-server/).
* Deja que los clientes esperen sin túnel y abran [túneles bajo demanda](/docs/remote-access/on-demand-tunnels/).
* Para ejecutar varios servidores, o varias organizaciones en uno, pasa a [Postgres](/docs/self-hosting/postgres/).
