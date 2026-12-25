---
title: "Escritorios remotos en tu propio servidor"
weight: 45
slug: remote-desktop
source_hash: d08dba2f335446cea9ae64f0751bca50a8412e513e4e61c40a3f0c3601f327ad
---
{{< toc >}}

Los [escritorios remotos en el navegador](/docs/remote-access/remote-desktop/) necesitan un programa más en el servidor:
`guacd` 1.6 o posterior, la parte de [Apache Guacamole](https://guacamole.apache.org/) que habla RDP. No necesitas nada
más de Guacamole. Hasta que se configure `guacd`, Procy no ofrece escritorios remotos.

## Cómo funciona {#how-it-works}

{{< mermaid class="text-center">}}
flowchart LR
  0[Navegador] -->|HTTPS| 1[Servidor de Procy] -->|puerto 4822| 2[guacd] -->|un puerto por escritorio| 1 -->|conexión existente| 3[Cliente de Procy] --> 4[RDP]
{{< /mermaid >}}

`guacd` nunca se conecta a un dispositivo. Para cada escritorio, `rportd` abre un puerto en `127.0.0.1` que acepta una
conexión, la cual debe presentar un secreto que solo recibió la conexión de `guacd` de ese escritorio. Los demás
programas de la máquina no consiguen nada con ese puerto.

`guacd` lee lo que envían las máquinas remotas, y está escrito en C. Así que ejecútalo **aislado**: sin privilegios, y
sin poder conectarse a nada más que a los puertos de `rportd`. Si no, una máquina maliciosa que logre entrar en `guacd`
puede llegar desde allí a tu base de datos, tu red interna o el servidor de metadatos de tu nube. Los pasos siguientes
lo consiguen.

## Un guacd, o uno para cada escritorio {#one-guacd-or-one-for-each-desktop}

El aislamiento mantiene `guacd` apartado de todo lo demás, pero no separa los escritorios entre sí. `guacd` tiene un
proceso para cada escritorio, y cada proceso hereda las conexiones abiertas de los demás y el puerto por el que llegan
las nuevas. Así que, con un único `guacd`, **una máquina que logra entrar en el proceso de su escritorio debe
considerarse dueña de todos los escritorios de ese servidor**: puede ver y controlar los que están abiertos, y obtener
el nombre de usuario y la contraseña de los que se abran después.

* **Un `guacd`** (pasos 1 a 4) es sencillo. Úsalo si de todos modos todos tus usuarios pueden usar todos tus dispositivos y confías en los dispositivos.
* **Uno para cada escritorio** ([más abajo](#one-guacd-for-each-desktop)) los mantiene separados. Úsalo si comparten el
  servidor personas que no confían entre sí, o máquinas que no controlas.

## 1. Configurar el aislamiento {#1-set-up-the-fence}

Esto funciona con `nftables` (`apt install nftables` o `dnf install nftables`) para un `guacd` que se ejecuta con el ID
de usuario 4822. Guárdalo como `/etc/guacd.nft`:

```shell
#!/usr/sbin/nft -f
# A qué puede conectarse guacd: los puertos de rportd para escritorios ([remote_desktop] bridge_ports), y nada más.
table inet guacd_fence
delete table inet guacd_fence
table inet guacd_fence {
  chain output {
    type filter hook output priority filter; policy accept;
    meta skuid 4822 jump guacd
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 ct state new meta skuid != 4822 reject with tcp reset
  }
  chain guacd {
    ct state established accept
    oifname "lo" ip daddr 127.0.0.1 tcp dport 31000-31099 accept
    counter reject
  }
}
```

Cárgalo al arrancar, antes de que nada pueda iniciar `guacd`. Guarda esto como `/etc/systemd/system/guacd-fence.service`:

```ini
[Unit]
Description=What guacd may connect to
After=nftables.service
PartOf=nftables.service
Before=docker.service guacd.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/nft -f /etc/guacd.nft

[Install]
WantedBy=multi-user.target
```

```shell
systemctl daemon-reload
systemctl enable --now guacd-fence
```

`nftables.service` elimina todas las reglas cuando arranca o se recarga. Haz que vuelva a cargar el aislamiento, o que
detenga `guacd` si eso falla, con `systemctl edit nftables` (para el paquete, escribe `systemctl stop guacd` en lugar de
`docker stop guacd`):

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

Si otra herramienta de tu servidor reemplaza todas las reglas, como tu propio `nft flush ruleset`, incluye allí también el archivo.

## 2. Instalar guacd {#2-install-guacd}

### Con Docker {#with-docker}

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

Úsalo tal cual: `--network host` con `--user 4822:4822` es aquello a lo que se aplica el aislamiento, y `-b 127.0.0.1`
impide que otros se conecten a él. No publiques el puerto con `-p`. Con Docker sin root o con espacios de nombres de
usuario (`userns-remap`), el aislamiento no se aplica, porque el ID de usuario es otro en el servidor.

### Como paquete {#as-a-package}

EPEL 9 y 10 (RHEL, AlmaLinux, Rocky Linux) tienen `guacd` 1.6. Los paquetes de Debian y Ubuntu son más antiguos o no
existen, así que usa Docker en esas distribuciones.

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

Dale el ID de usuario del aislamiento y quítale lo que no necesita, con `systemctl edit guacd`:

```ini
[Service]
User=4822
Group=4822
ExecStart=
ExecStart=/usr/sbin/guacd -f -b 127.0.0.1 -l 4822 -L warning
Environment=HOME=/tmp
MemoryMax=1G
CapabilityBoundingSet=
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
```

Después, `systemctl enable --now guacd`.

## 3. Configurar el servidor {#3-configure-the-server}

Añade esto a `rportd.conf` y reinicia `rportd`:

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## los puertos que permite el aislamiento
  bridge_ports = "31000-31099"
  ## cuántos escritorios puede haber abiertos a la vez, de todos los usuarios
  max_sessions = 10
  ## cuántos de ellos puede tener una organización; sin esto, todos
  # max_sessions_per_organization = 5
```

Un usuario puede tener como máximo la mitad de `max_sessions`, para que nadie deje fuera a los demás. Cuando todos están
en uso, el escritorio de una pestaña que se cerró hace más de 30 segundos deja sitio para uno nuevo, o al cabo de 3
segundos para uno nuevo del mismo usuario.

Mantén `guacd` en la misma máquina que `rportd`: la conexión entre ellos no va cifrada, y por ella pasan contraseñas.

`GET /api/v1/status` indica ahora `"remote_desktop": true` en `capabilities`, y los dispositivos con Windows tienen el
botón **Escritorio remoto**. Si no, busca `guacd` en el registro de `rportd`.

No es el `guacd_address` de la sección `[server]`, que es para los [túneles RDP con
proxy](/docs/remote-access/rdp-proxy/). Ambos pueden usar el mismo `guacd`, pero con este aislamiento esos túneles no
funcionan.

## 4. Comprobar el aislamiento {#4-check-the-fence}

Cada uno de estos comandos debe fallar al instante. `4822` es el usuario con el que se ejecuta `guacd`:

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # la dirección de tu API de Procy
```

Vuelve a probarlo después de `systemctl reload nftables`.

## Un guacd para cada escritorio {#one-guacd-for-each-desktop}

En este caso, cada `guacd` atiende un escritorio a la vez, con su propio usuario y su propia red, en la que no hay nada
más que `rportd`. Antes de que atienda otro escritorio, `systemd` termina todos sus procesos y su red y lo vuelve a
iniciar desde cero. `rportd` espera a que termine, y nunca da una contraseña a un `guacd` que ya tuvo un escritorio.
Pide el reinicio a través de un socket Unix que solo puede usar `rportd` y que no sirve para nada más.

Necesitas Linux con `systemd` 252 o posterior, `nftables` e `iproute2`, y Docker o el paquete de `guacd` 1.6. `rportd`
debe ejecutarse como el usuario `rport`. Los archivos están en
[opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each). Haz esto en lugar de los pasos 1 a 4:

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # o: ./install.sh package 3
```

El número es cuántos escritorios puede haber abiertos a la vez. Con `docker`, la imagen solo se descarga y se
descomprime en `/opt/guacd`: no se ejecuta ningún contenedor, porque los contenedores con `--network host` podrían
pasarse conexiones abiertas entre sí. `guacd` se ejecuta como los servicios `guacd@4831`, `guacd@4832`, etc. Vuelve a
ejecutar el script para cambiar el número, o con una imagen más reciente en `GUACD_IMAGE`.

Después añade esto a `rportd.conf` y reinicia `rportd`:

```toml
[remote_desktop]
  ## un guacd en cada uno de estos puertos
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## un puerto para cada guacd: los mismos números con un 2 delante
  bridge_ports = "24831-24833"
```

Solo un `rportd` puede usar un conjunto de `guacd`.

Para comprobarlo, ejecuta `./test.sh` como root mientras nadie tenga un escritorio abierto. Prueba lo que podría hacer
un `guacd` comprometido, como llegar a tu base de datos o pasar su puerto a otro, y termina todos los escritorios. Cada
línea indica `ok`, `WRONG`, o `SKIP` para lo que tu máquina no puede comprobar. Necesita `python3` y al menos tres
`guacd`.

Si `rportd` registra que el gestor de servicios se negó, `journalctl -u 'guacd-restart@*'` indica el motivo. `rportd` no
usa ese `guacd`, y lo vuelve a intentar cada 15 segundos.

## Memoria {#memory}

Un escritorio de 1920 × 1080 necesita unos 80 MB: 75 MB en `guacd` y 5 MB en `rportd`, medidos con `xrdp`. Un `guacd`
sin escritorio necesita 10 MB. Con un `guacd` para cada escritorio, añade 3 MB para sus conexiones. Windows puede usar
hasta 100 MB más, porque guarda imágenes en el otro extremo para enviarlas una sola vez. Así que calcula 200 MB por
escritorio. El escritorio más grande, 3840 × 2160, necesita unos 260 MB con `xrdp`; calcula 400 MB si tus usuarios
tienen pantallas así. `max_sessions` multiplicado por esa cifra es lo que necesita `guacd`; su límite de memoria
indicado más arriba debería coincidir.

Un escritorio en el que se mueve poco apenas necesita CPU. Uno que muestra un vídeo a pantalla completa usa un núcleo de
CPU entero o más. Pon un límite a `guacd` (`--cpus 1.5`, o `CPUQuota=150%` para el paquete) en un servidor pequeño que
también atienda a tus dispositivos.

## Proxy inverso {#reverse-proxy}

Deja que los websockets bajo `/api/v1/ws/` permanezcan abiertos mucho tiempo, por ejemplo con `proxy_read_timeout 24h;`
en nginx, como para el [terminal](/docs/remote-access/terminal/#self-hosted-settings). Con varios procesos de la API,
cada uno necesita su propio `guacd` y sus puertos en su máquina, y el balanceador de carga debe enviar un navegador
siempre al mismo proceso (afinidad por cookie). Sin eso, un escritorio que pierde su conexión pide volver a conectarse.

## Actualizaciones {#updates}

`guacd` está expuesto a todas las máquinas a las que se conectan tus usuarios. Sigue los [informes de seguridad de
Guacamole](https://guacamole.apache.org/security/) y actualízalo poco después de que salga una corrección. Los
escritorios abiertos terminan cuando se reinicia; los usuarios vuelven a conectarse y encuentran sus programas como los
dejaron.
