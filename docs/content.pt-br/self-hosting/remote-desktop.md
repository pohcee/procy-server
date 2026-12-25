---
title: "Áreas de trabalho remotas no seu próprio servidor"
weight: 45
slug: remote-desktop
source_hash: d08dba2f335446cea9ae64f0751bca50a8412e513e4e61c40a3f0c3601f327ad
---
{{< toc >}}

As [áreas de trabalho remotas no navegador](/docs/remote-access/remote-desktop/) precisam de mais um programa no servidor: o `guacd` 1.6 ou mais recente, a parte do [Apache Guacamole](https://guacamole.apache.org/) que fala RDP. Você não precisa de mais nada do Guacamole. Enquanto o `guacd` não estiver configurado, o Procy não oferece áreas de trabalho remotas.

## Como funciona {#how-it-works}

{{< mermaid class="text-center">}}
flowchart LR
  0[Navegador] -->|HTTPS| 1[Servidor Procy] -->|porta 4822| 2[guacd] -->|uma porta por área de trabalho| 1 -->|conexão existente| 3[Cliente Procy] --> 4[RDP]
{{< /mermaid >}}

O `guacd` nunca se conecta a um dispositivo. Para cada área de trabalho, o `rportd` abre uma porta em `127.0.0.1` que aceita uma única conexão, que precisa apresentar um segredo dado somente à conexão do `guacd` dessa área de trabalho. Outros programas na máquina não conseguem nada com essa porta.

O `guacd` lê o que as máquinas remotas enviam, e é escrito em C. Por isso, execute-o **cercado**: sem privilégios e sem poder se conectar a nada além das portas do `rportd`. Caso contrário, uma máquina maliciosa que invada o `guacd` pode alcançar a partir dali o seu banco de dados, a sua rede interna ou o servidor de metadados da sua nuvem. Os passos abaixo fazem isso.

## Um guacd, ou um para cada área de trabalho {#one-guacd-or-one-for-each-desktop}

A cerca mantém o `guacd` longe de todo o resto, mas não mantém as áreas de trabalho longe umas das outras. O `guacd` tem um processo para cada área de trabalho, e cada processo herda as conexões abertas dos outros e a porta onde chegam as novas. Então, com um único `guacd`, **uma máquina que invade o processo da sua área de trabalho precisa ser tratada como tendo acesso a todas as áreas de trabalho desse servidor**: ela pode ver e controlar as que estão abertas, e obter o nome de usuário e a senha das que forem abertas depois.

* **Um `guacd`** (passos 1 a 4) é simples. Use-o se todos os seus usuários podem usar todos os seus dispositivos de qualquer forma, e se você confia nos dispositivos.
* **Um para cada área de trabalho** ([abaixo](#one-guacd-for-each-desktop)) as mantém separadas. Use-o se pessoas que não confiam umas nas outras, ou máquinas que você não controla, compartilham o servidor.

## 1. Configurar a cerca {#1-set-up-the-fence}

Isto funciona com o `nftables` (`apt install nftables` ou `dnf install nftables`) para um `guacd` que roda com o ID de usuário 4822. Salve como `/etc/guacd.nft`:

```shell
#!/usr/sbin/nft -f
# A que o guacd pode se conectar: às portas do rportd para áreas de trabalho ([remote_desktop] bridge_ports), e a nada mais.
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

Carregue-o na inicialização, antes que qualquer coisa possa iniciar o `guacd`. Salve isto como `/etc/systemd/system/guacd-fence.service`:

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

O `nftables.service` remove todas as regras quando inicia ou recarrega. Faça-o carregar a cerca de novo, ou parar o `guacd` se isso falhar, com `systemctl edit nftables` (para o pacote, escreva `systemctl stop guacd` no lugar de `docker stop guacd`):

```ini
[Service]
ExecStartPost=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
ExecReload=-/bin/sh -c '/usr/sbin/nft -f /etc/guacd.nft || docker stop guacd'
```

Se outra ferramenta no seu servidor substituir todas as regras, como o seu próprio `nft flush ruleset`, inclua o arquivo ali também.

## 2. Instalar o guacd {#2-install-guacd}

### Com Docker {#with-docker}

```shell
docker run -d --name guacd --restart unless-stopped \
  --network host --user 4822:4822 \
  --read-only --tmpfs /tmp -e HOME=/tmp \
  --cap-drop ALL --security-opt no-new-privileges \
  --memory 1g --memory-swap 1g --pids-limit 1024 \
  guacamole/guacd:1.6.0 -b 127.0.0.1 -l 4822 -L warning
```

Use-o exatamente assim: `--network host` com `--user 4822:4822` é o que faz a cerca se aplicar, e `-b 127.0.0.1` impede que outros se conectem a ele. Não publique a porta com `-p`. Com Docker rootless ou namespaces de usuário (`userns-remap`), a cerca não se aplica, porque o ID de usuário é outro no servidor.

### Como pacote {#as-a-package}

O EPEL 9 e 10 (RHEL, AlmaLinux, Rocky Linux) têm o `guacd` 1.6. Os pacotes do Debian e do Ubuntu são mais antigos ou não existem, então use o Docker nesses sistemas.

```shell
dnf install epel-release
dnf install guacd libguac-client-rdp
groupadd --system --gid 4822 procy-guacd
useradd --system --uid 4822 --gid 4822 --no-create-home --shell /sbin/nologin procy-guacd
```

Dê a ele o ID de usuário da cerca e retire o que ele não precisa, com `systemctl edit guacd`:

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

Depois, `systemctl enable --now guacd`.

## 3. Configurar o servidor {#3-configure-the-server}

Adicione isto ao `rportd.conf` e reinicie o `rportd`:

```toml
[remote_desktop]
  guacd_address = "127.0.0.1:4822"
  ## as portas que a cerca permite
  bridge_ports = "31000-31099"
  ## quantas áreas de trabalho podem estar abertas ao mesmo tempo, somando todos os usuários
  max_sessions = 10
  ## quantas delas uma organização pode ter; sem isso, todas
  # max_sessions_per_organization = 5
```

Um usuário pode ter no máximo metade de `max_sessions`, para que ninguém impeça os outros de entrar. Quando todas estão em uso, a área de trabalho de uma aba fechada há mais de 30 segundos abre espaço para uma nova, ou após 3 segundos para uma nova do mesmo usuário.

Mantenha o `guacd` na mesma máquina que o `rportd`: a conexão entre eles não é criptografada, e as senhas passam por ela.

`GET /api/v1/status` passa a informar `"remote_desktop": true` em `capabilities`, e os dispositivos com Windows têm o botão **Área de trabalho remota**. Se não, procure `guacd` no log do `rportd`.

Este não é o `guacd_address` da seção `[server]`, que serve para os [túneis RDP com proxy](/docs/remote-access/rdp-proxy/). Os dois podem usar o mesmo `guacd`, mas com esta cerca esses túneis não funcionam.

## 4. Verificar a cerca {#4-check-the-fence}

Cada um destes precisa falhar na hora. `4822` é o usuário com o qual o `guacd` roda:

```shell
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 https://example.com
setpriv --reuid 4822 --regid 4822 --clear-groups curl -m 3 http://127.0.0.1:3000   # o endereço da sua API do Procy
```

Tente de novo depois de `systemctl reload nftables`.

## Um guacd para cada área de trabalho {#one-guacd-for-each-desktop}

Cada `guacd` atende então uma área de trabalho de cada vez, com o seu próprio usuário e a sua própria rede, na qual não há nada além do `rportd`. Antes de atender outra área de trabalho, o `systemd` encerra todos os processos dele e a rede dele e o inicia do zero. O `rportd` espera por isso e nunca dá uma senha a um `guacd` que já teve uma área de trabalho antes. Ele pede o reinício por um socket Unix que só o `rportd` pode usar, e que não pode fazer mais nada.

Você precisa de Linux com `systemd` 252 ou mais recente, `nftables` e `iproute2`, e Docker ou o pacote do `guacd` 1.6. O `rportd` precisa rodar com o usuário `rport`. Os arquivos estão em [opt/guacd/each](https://github.com/pohcee/procy-server/tree/main/opt/guacd/each). Faça isto no lugar dos passos 1 a 4:

```shell
git clone --depth 1 https://github.com/pohcee/procy-server
cd procy-server/opt/guacd/each
./install.sh docker 3    # ou: ./install.sh package 3
```

O número é quantas áreas de trabalho podem estar abertas ao mesmo tempo. Com `docker`, a imagem só é baixada e descompactada em `/opt/guacd`: nenhum contêiner roda, porque contêineres com `--network host` poderiam passar conexões abertas uns aos outros. O `guacd` roda como os serviços `guacd@4831`, `guacd@4832` e assim por diante. Execute o script de novo para outro número, ou com uma imagem mais recente em `GUACD_IMAGE`.

Depois, adicione isto ao `rportd.conf` e reinicie o `rportd`:

```toml
[remote_desktop]
  ## um guacd em cada uma destas portas
  guacd_address = "127.0.0.1:4831-4833"
  guacd_restart_socket = "/run/guacd-restart.sock"
  ## uma porta para cada guacd: os mesmos números com um 2 na frente
  bridge_ports = "24831-24833"
```

Somente um `rportd` pode usar um conjunto de `guacd`.

Para verificar, execute `./test.sh` como root enquanto ninguém tiver uma área de trabalho aberta. Ele tenta o que um `guacd` invadido poderia fazer, como alcançar o seu banco de dados ou passar a sua porta para outro, e encerra todas as áreas de trabalho. Cada linha diz `ok`, `WRONG`, ou `SKIP` para o que a sua máquina não consegue verificar. Ele precisa do `python3` e de pelo menos três `guacd`.

Se o `rportd` registrar que o gerenciador de serviços recusou, `journalctl -u 'guacd-restart@*'` diz por quê. O `rportd` não usa esse `guacd` e tenta de novo a cada 15 segundos.

## Memória {#memory}

Uma área de trabalho de 1920 × 1080 precisa de cerca de 80 MB: 75 MB no `guacd` e 5 MB no `rportd`, medidos com o `xrdp`. Um `guacd` sem área de trabalho precisa de 10 MB. Com um `guacd` para cada área de trabalho, some 3 MB para as conexões dele. O Windows pode usar até 100 MB a mais, porque guarda imagens do outro lado para enviá-las uma única vez. Então planeje 200 MB para cada uma. A maior área de trabalho, 3840 × 2160, precisa de cerca de 260 MB com o `xrdp`; planeje 400 MB se os seus usuários tiverem telas assim. `max_sessions` vezes esse valor é o que o `guacd` precisa; o limite de memória dele acima deve corresponder a isso.

Uma área de trabalho com pouco movimento quase não usa CPU. Uma que mostra um vídeo em tela cheia usa um núcleo de CPU inteiro ou mais. Dê ao `guacd` um limite (`--cpus 1.5`, ou `CPUQuota=150%` para o pacote) em um servidor pequeno que também atende os seus dispositivos.

## Proxy reverso {#reverse-proxy}

Deixe os websockets em `/api/v1/ws/` ficarem abertos por bastante tempo, por exemplo com `proxy_read_timeout 24h;` no nginx, como para o [terminal](/docs/remote-access/terminal/#self-hosted-settings). Com vários processos de API, cada um precisa do seu próprio `guacd` e das suas portas na máquina dele, e o balanceador de carga precisa enviar um navegador sempre para o mesmo processo (afinidade por cookie). Sem isso, uma área de trabalho que perde a conexão pede para se conectar de novo.

## Atualizações {#updates}

O `guacd` fica exposto a todas as máquinas às quais os seus usuários se conectam. Acompanhe os [relatórios de segurança do Guacamole](https://guacamole.apache.org/security/) e atualize-o logo depois de uma correção. As áreas de trabalho abertas terminam quando ele reinicia; os usuários se conectam de novo e encontram os seus programas como os deixaram.
