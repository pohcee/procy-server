---
title: "procy-cli: a linha de comando do Procy"
weight: 20
slug: cli
source_hash: 00a0a0ede4f7e9a655c1b264f3bb0903a862091199886110f9cd924b48a513b3
---
{{< toc >}}

O `procy` é um único programa para trabalhar com dispositivos a partir do seu terminal: listá-los, abrir sessões SSH e áreas de trabalho
remotas, copiar e sincronizar arquivos, mapear unidades, redirecionar portas e abrir túneis, tudo pelo seu login no Procy. Ele roda no
Linux, macOS, FreeBSD e Windows, e funciona com o Procy hospedado e com servidores auto-hospedados. O código-fonte está em [github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli).

## Instalar {#install}

No Linux, macOS e FreeBSD (execute de novo para atualizar):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

No Windows, no PowerShell (execute de novo para atualizar):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Depois, entre, com o nome do seu próprio servidor se você mesmo o hospeda:

```shell
procy login --host procy.sh
```

O instalador instala a versão mais nova só para você, sem precisar de administrador. No Linux, macOS e FreeBSD, os
comandos em `~/.local/bin` levam todos ao mesmo programa, com autocompletar para bash e zsh. Alguns comandos usam programas do
sistema: `ssh`, `scp`, `rsync`, `sshfs` e, para as [unidades](#procy-mount), o FUSE 3. O instalador diz quais estão
faltando e não instala mais nada. Com `PROCY_INSTALL_PACKAGES=yes`, ele os instala com o seu gerenciador de pacotes
(Debian, Ubuntu, Fedora, openSUSE, Arch e derivados), para o que o `sudo` pode pedir a sua senha.

No Windows, o `procy.exe` tem os mesmos comandos, exceto `rsync` e `sshfs`. O instalador também instala o driver das
unidades, para o que o Windows pede um administrador.

Os comandos usam o proxy em `HTTPS_PROXY` ou `ALL_PROXY` (também SOCKS5) e respeitam `NO_PROXY`. Atrás de um proxy que
inspeciona HTTPS, defina `PROCY_CA_FILE` com o certificado dele.

Para remover os comandos do Linux, execute `~/.local/share/procy/cli/uninstall.sh`.

### Com um token de API {#with-an-api-token}

Para automação, ou em vez de fazer login, crie um [token de API](/docs/api-and-cli/api-authentication/) (escopo
**Leitura + escrita**, já que os comandos criam túneis) e defina isto no perfil do seu shell:

```bash
export PROCY_HOST=procy.sh                          # o servidor; a API fica em https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

Para um servidor auto-hospedado, defina `PROCY_HOST` com o nome de host dele. O servidor precisa ser acessível por HTTPS.

{{< hint type=note >}}
Os comandos se chamavam `rport-*` antes. `rport-clients`, `rport-ssh` e os outros ainda são instalados como
wrappers que executam o comando `procy-*` correspondente, e `RPORT_HOST` / `RPORT_CREDENTIALS` ainda são lidas quando as
variáveis `PROCY_*` não estão definidas. Passe a usar os nomes novos; os antigos serão removidos em uma futura versão principal.
{{< /hint >}}

## Como ele encontra e alcança os dispositivos {#how-it-finds-and-reaches-devices}

Os comandos recebem um dispositivo pelo **nome**, que precisa corresponder a exatamente um dispositivo.

Para alcançar um dispositivo, `procy ssh`, `scp`, `rsync`, `sshfs` e `rdp` se conectam pelo seu login, com
[`procy connect`](#procy-connect): nenhuma porta é aberta no servidor, e o seu computador só precisa da porta de saída 443.
Veja em [conectar com o procy](/docs/remote-access/connecting-with-procy/) o que significam as mensagens sobre criptografia.

Quando o servidor ainda não consegue fazer isso, eles abrem (ou reutilizam) um [túnel sob demanda](/docs/remote-access/on-demand-tunnels/)
para a porta do dispositivo, permitido só a partir do seu endereço IP público atual e fechado depois de 5 minutos ocioso, e
avisam. Com `--end-to-end` ou `PROCY_END_TO_END=1`, eles param em vez disso. Se a sua organização está com as
[portas públicas](/docs/hosted/organizations/#public-ports) desativadas, eles também param, com o código de saída 2: "This Procy server can't
connect through a sign-in, and public ports are off in your organization. Ask an administrator."

Um dispositivo pode recusar conexões (veja
[o que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Nesse caso, os comandos imprimem
a mensagem do servidor, como "NAME doesn't accept connections from people's procy (its [connections] accept_people
setting).", e param com o código de saída 2. Nada mais é tentado.

O nome de usuário SSH vem da [credencial](/docs/remote-access/terminal/#credentials) SSH padrão do dispositivo; adicione uma na
aba **Configurações → Credenciais e metadados** do dispositivo. Sem ela, é usado o item `ssh-user` do cofre do dispositivo e depois o nome de usuário da credencial
RDP dele: um dispositivo Windows não precisa de credencial SSH. Só o nome de usuário é lido: autentique-se no SSH como de costume, por
exemplo com a sua chave SSH.

Com `--path direct-first` ou `--path direct`, ou com `PROCY_PATH`, os dados vão direto para o dispositivo em vez de passar pelo
servidor do Procy. Veja [direto para o dispositivo](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Comandos {#commands}

Todos os comandos mostram a ajuda com `-h` ou `--help`.

### procy-clients {#procy-clients}

Lista os dispositivos com o status, o nome de host e o número de túneis.

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` ou `--status=offline` (`-o` é a forma curta de online) filtra pelo status.
* `--json` imprime a resposta bruta da API, para scripts.

### procy forward {#procy-forward}

Redireciona uma porta de um dispositivo, ou de um host na rede dele, para `localhost` no seu computador:

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` escuta em uma porta local diferente da do dispositivo. Uma porta em uso é um erro.
* `--end-to-end` recusa conexões que não seriam criptografadas até o dispositivo.
* `--path` diz por onde as conexões vão: `relay`, `direct-first` ou `direct`.
* `--wait SECONDS` é quanto tempo ele espera por um servidor ou dispositivo que some por um momento (60, a menos que
  `PROCY_CONNECT_WAIT` indique outro tempo; `0` não espera).

Ele escuta só em `127.0.0.1` e `::1`, até Ctrl+C, um logout, a perda do seu acesso ou uma recusa do
dispositivo. Quando o servidor ou o dispositivo some por um momento, ele continua escutando, e as novas conexões esperam. Detalhes em
[conectar com o procy](/docs/remote-access/connecting-with-procy/#forward-a-port).

### procy connect {#procy-connect}

Conecta a entrada e a saída padrão a uma porta de um dispositivo, para o `ProxyCommand` na sua configuração SSH e para scripts:

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` repassa os bytes; as mensagens vão para a saída de erro padrão. `--quiet` omite as primeiras, mas nunca a
  frase que diz que a conexão não é criptografada até o dispositivo.
* `--check` só pergunta ao servidor se você pode se conectar e imprime a resposta dele em JSON. Ele responde na hora, a menos que
  `--wait` ou `PROCY_CONNECT_WAIT` seja informado.
* `--wait SECONDS`: quanto tempo esperar ao se conectar quando o servidor ou o dispositivo some por um momento (60 por
  padrão, `0` não espera). Veja
  [quando o servidor ou o dispositivo some por um momento](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).
* `--scheme` nomeia o serviço (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) na atividade dos túneis.
* Uma conexão criptografada até o dispositivo continua depois de uma breve interrupção do caminho, quando o servidor e o dispositivo suportam;
  `PROCY_RESUME=0` desativa isso. Veja
  [conexões que continuam depois de uma interrupção](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).
* `--end-to-end` recusa uma conexão que não seria criptografada até o dispositivo.
* `--path` diz por onde a conexão vai: `relay`, `direct-first` ou `direct`.

| Código de saída | Significado |
| --- | --- |
| `0` | concluído |
| `1` | um erro: a rede, um proxy, o login terminou |
| `2` | recusado (sem acesso, dispositivo offline, não permitido no dispositivo, ...); nada mais é tentado |
| `3` | o servidor Procy é antigo demais para isso; quem chamou pode abrir um túnel no lugar |
| `4` | `--end-to-end`, e a conexão não seria criptografada até o dispositivo |
| `5` | `--path direct`, e não há conexão direta |

Um exemplo de `ssh_config` está em [conectar com o procy](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration).

### procy-status {#procy-status}

Imprime o status do servidor em JSON (`GET /status`).

### procy-ssh {#procy-ssh}

Abre uma sessão SSH em um dispositivo ou executa um comando ali:

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` imprime o que ele faz, para diagnóstico, incluindo o `ProxyCommand` que ele passa ao SSH. As verificações de chave de host são ignoradas,
como antes.

No Windows, `procy ssh` usa o cliente OpenSSH do Windows (Configurações → Sistema → Recursos opcionais → Cliente OpenSSH).
Nada mais no procy precisa dele.

### procy-rdp {#procy-rdp}

Abre o programa de área de trabalho remota do seu próprio computador em um dispositivo:

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

A porta do dispositivo é `3389`, a menos que você informe outra. Com um terceiro argumento, você se conecta através do dispositivo a outro
host na rede dele.

Ele redireciona uma porta local livre para o dispositivo (como faz o [`procy forward`](#procy-forward)), inicia o seu programa de área de trabalho
remota nela e para quando o programa é fechado. Ele inicia o primeiro programa que encontrar: Conexão de Área de Trabalho Remota
(Windows), FreeRDP, Remmina, KRDC, rdesktop ou o aplicativo para arquivos `.rdp` no macOS (Windows App). Se não houver nenhum, ele
avisa e não conecta nada.

O nome de usuário é o da [credencial](/docs/remote-access/terminal/#credentials) padrão de área de trabalho remota do dispositivo,
ou o que você informar com `-u`. O programa pede a senha: senhas salvas não são usadas. `procy rdp` precisa do
procy-cli 1.3.0 ou mais novo.

### procy-scp {#procy-scp}

Copia arquivos de ou para um dispositivo. Escreva o lado remoto como `<device name>:<path>`:

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync {#procy-rsync}

Sincroniza arquivos ou pastas com rsync sobre SSH. `-d` exclui no destino os arquivos que não estão na origem
(`rsync --delete`):

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs {#procy-sshfs}

Monta localmente uma pasta de um dispositivo com SSHFS:

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount {#procy-mount}

{{< hint type=note >}}
Isto é um beta, desde o procy-cli 1.4.0. Mantenha um backup dos arquivos importantes.
{{< /hint >}}

[Mapeia uma pasta de um dispositivo](/docs/remote-access/drives/), ou um compartilhamento na rede dele, como uma unidade deste computador. Isso
não usa SSH no seu computador, e um dispositivo Windows também não precisa.

```bash
procy mount web-01:/var/www ~/www               # uma pasta de um dispositivo
procy mount web-01://nas/projects ~/projects    # um compartilhamento que o dispositivo alcança
procy mount 'office-pc:C:\Data' ~/data          # uma pasta de um dispositivo Windows
procy mounts                                    # as suas unidades e o que ainda não foi salvo
procy mount                                     # o mesmo, e como montar o armazenamento compartilhado, se você puder
procy unmount ~/www
```

| Opção | O que faz |
| --- | --- |
| `--as 'DOMAIN\user'` | entra com esta conta: com a senha dela salva no Procy, ou a senha é pedida a você |
| `--read-only` | não altera nada no dispositivo |
| `--at-login` | mapeia a unidade de novo toda vez que você entra neste computador |
| `procy unmount --now` | não espera pelos arquivos que ainda não foram salvos; eles são enviados quando você mapear a unidade de novo |
| `procy unmount --forget` | também encerra o `--at-login` e exclui o que é guardado para a unidade neste computador |
| `procy unmount --all` | desmapeia todas as suas unidades |

`--forget` também exclui os arquivos que ainda não foram salvos, se você adicionar `--now` ou se a unidade não estiver mapeada.

**No Linux** você precisa do FUSE 3 (o pacote `fuse3`), em amd64 ou arm64. Na primeira vez, o comando baixa o programa
`procy-drive` da [release](https://github.com/pohcee/procy-cli/releases) da versão dele e o confere.

**No Windows** você não precisa de Bash nem dos outros comandos. Execute isto no PowerShell. Ele instala o `procy.exe` e o driver
de unidades [WinFsp](https://winfsp.dev), para o que o Windows pede um administrador:

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Depois, entre no seu servidor e mapeie uma unidade para uma letra:

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

Um dispositivo com `accept_from_server = false` não aceita unidades. `procy mount` então imprime "NAME doesn't accept connections
made by the Procy server (its [connections] accept_from_server setting).", e no Linux e no macOS
"Use procy sshfs DEVICE instead.", e para com o código de saída 2.

### procy mount shared {#procy-mount-shared}

{{< hint type=note >}}
Isto é um beta, desde o procy-cli 1.16.0. Requer um servidor com armazenamento compartilhado (0.45.0 ou mais recente).
{{< /hint >}}

Abra o [armazenamento compartilhado](/docs/remote-access/shared-storage/) da sua organização como unidade deste
computador. Um administrador o ativa e dá acesso a grupos de usuários no site (**Configurações → Armazenamento em nuvem →
Armazenamento compartilhado**).

```shell
procy mount shared S:                     # Windows: uma letra de unidade
procy mount shared ~/shared               # Linux: uma pasta vazia
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # quanto do que foi só lido fica guardado aqui (padrão 10 GiB)
procy unmount shared
```

Os arquivos vão diretamente entre este computador e o Google; o servidor só dá acesso, por 15 minutos de cada vez, às
pastas que os seus grupos de usuários podem usar. As pastas que você só pode ler são somente leitura na unidade, e as
pastas que você não pode ver não aparecem. `--at-login` a monta de novo a cada login, como nas outras unidades. `--as`
não serve para o armazenamento compartilhado: ele usa o seu login no Procy. Como o `procy mount`, funciona no Linux
(amd64 e arm64) e no Windows.

| Mensagem | O que significa |
| --- | --- |
| "shared storage isn't turned on in this organization" | um administrador o ativa no site |
| "you have no access to shared storage" | nenhuma regra dá acesso a um dos seus grupos de usuários |
| um programa não consegue salvar: somente leitura | você só pode ler esta pasta. `procy mounts` mostra com "Read only: …" os salvamentos que aguardavam |
| um programa não consegue salvar: disco cheio | o armazenamento do Procy passou do limite. Salvamentos pendentes ficam aqui (`procy mounts`) e sobem depois |
| "Shared storage can't be used: …" | o armazenamento compartilhado foi desativado, ou o lugar dele não pode ser usado agora |
| "An administrator ended this session of shared storage." | a unidade foi desconectada no site. Os arquivos ainda não salvos ficam neste computador |
| "An administrator moved shared storage to another place." | monte-o de novo: `procy mount shared` |
| "this Procy server has no shared storage" | o servidor é anterior à 0.45.0 |

### procy storage {#procy-storage}

{{< hint type=note >}}
Isto é um beta, desde o procy-cli 1.15.0. Requer um servidor com armazenamento em nuvem (0.44.0 ou mais recente).
{{< /hint >}}

Veja e execute o [armazenamento em nuvem](/docs/remote-access/cloud-storage/) da sua organização: cópias de pastas de
dispositivos para buckets do Google Cloud Storage, e unidades na nuvem. Eles são configurados no site; estes comandos os
mostram e iniciam, pausam e retomam cópias.

```shell
procy storage locations          # the storage locations (buckets), and how devices reach them
procy storage list               # every copy and cloud drive, with its state
procy storage list file-server   # those of one device
procy storage run COPY           # start a copy now, not at its next check
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # let a held copy go on that would delete many files
```

`COPY` é o id que `procy storage list` mostra. `--json` imprime o que o servidor respondeu. Executar, pausar, retomar e
continuar cópias é para administradores. Com um servidor sem armazenamento em nuvem, os comandos dizem isso.

`procy storage drive` e `procy storage capabilities` são para o cliente Procy em um dispositivo, que os usa para
executar unidades na nuvem. Não são para pessoas.

### procy operator {#procy-operator}

Para os operadores da plataforma, os administradores da organização `_system`: os
[recursos que os operadores ativam](/docs/self-hosting/multi-tenancy/#operator-enabled-features) para cada organização, e
as solicitações das organizações por eles. Desde o procy-cli 1.16.0, com um servidor 0.45.0 ou mais recente.

```shell
procy operator org show ORG                                # os recursos e as solicitações em aberto de uma organização
procy operator org set ORG procy-storage on --limit 50GB   # armazenamento do Procy, com o limite de tamanho da organização
procy operator org set ORG desktop-recordings off
procy operator requests                                    # as solicitações em aberto de todas as organizações
procy operator requests --decline ID --answer "TEXT"       # os administradores recebem a resposta por e-mail
```

`ORG` é o id ou o nome de uma organização. Ativar um recurso também fecha a solicitação em aberto dele. Sem `--limit`, a
organização mantém o limite dela, ou o padrão do servidor. Desativar o armazenamento do Procy encerra o acesso a ele na
hora, e os arquivos dele são excluídos após 30 dias, a menos que ele seja ativado de novo antes disso. `--json` imprime
o que o servidor respondeu. Qualquer outra pessoa recebe "Only Procy's operators (administrators of the organization
_system) may do this."

### procy direct {#procy-direct}

Para administradores: [conexões diretas](/docs/devices/direct-connections/).

```text
procy direct                                      # o que está configurado para a organização
procy direct path direct-first                    # como o procy se conecta, a menos que um comando diga outra coisa
procy direct key add 2026-a public.pem            # a chave com que o seu aplicativo web assina
procy direct page add https://app.example.com     # as páginas dele
procy direct tunnel DEVICE 8090                   # deixa as páginas alcançarem esta única porta do dispositivo
procy direct tunnel DEVICE 8090 --path direct     # o mesmo, mas nunca pelo servidor do Procy
procy direct port DEVICE 7651                     # uma porta UDP que o roteador do local encaminha para o dispositivo
procy direct check DEVICE                         # se as conexões diretas podem funcionar ali
```

`procy direct --help` lista todos os comandos. `--json` imprime o que o servidor respondeu.

### procy-tunnel {#procy-tunnel}

Abre (ou reutiliza) um túnel e imprime como alcançá-lo, para usar nos seus próprios scripts. Para alcançar uma porta sem abrir uma no
servidor, use o [`procy forward`](#procy-forward). O segundo argumento é a porta do
dispositivo (padrão `22`):

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

A saída é `<ssh-user>|<host>|<port>`; para uma área de trabalho remota (porta 3389), nenhum nome de usuário SSH é necessário, e ele fica vazio.
Informe um terceiro argumento para redirecionar através do dispositivo para outro host na rede dele; a saída passa a ser
`<host>|<port>`, e o túnel fecha depois de 60 minutos ocioso:

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

Um túnel é uma porta pública, então precisa que as [portas públicas](/docs/hosted/organizations/#public-ports) da sua organização
o permitam. Quando não permitem, `procy tunnel` imprime o motivo na
saída de erro padrão e para com o código de saída 2:

* **Portas públicas desativadas:** "Public ports are off in your organization. Use procy forward DEVICE PORT instead." Para SSH e
  área de trabalho remota, ele acrescenta "(procy ssh DEVICE / procy rdp DEVICE connect without a port.)"
* **Uma lista de IPs exigida, ou uma ampla demais:** a mensagem do servidor, como "This organization allows public
  ports only with an IP list. Add the addresses that may connect."

### procy-metadata {#procy-metadata}

Imprime todos os itens do [cofre](/docs/automation/vault/) de um dispositivo como um único objeto JSON:

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials {#procy-credentials}

Lista as credenciais salvas de um dispositivo, sem senhas nem chaves. `--json` as imprime em JSON:

```shell
procy credentials client-01
```

## Solução de problemas {#troubleshooting}

* **Authentication failed (HTTP 401):** verifique `PROCY_CREDENTIALS` (nome de usuário e token). Os comandos param no
  primeiro `401`, porque falhas repetidas fazem você ser bloqueado temporariamente.
* **Rate limited (HTTP 429):** tentativas malsucedidas demais; espere antes de tentar de novo.
* **Unable to find exact match for client:** o nome não corresponde a nenhum dispositivo, ou corresponde a vários. Verifique com `procy-clients`.
* **Client is not connected:** o dispositivo está offline.
* **Um proxy, ou inspeção de TLS:** defina `HTTPS_PROXY`, e `PROCY_CA_FILE` para um proxy com certificado próprio; veja
  [proxies](/docs/remote-access/connecting-with-procy/#proxies).
* **Nenhum nome de usuário SSH para o dispositivo:** adicione uma credencial SSH, ou no Windows uma credencial RDP, na aba **Configurações → Credenciais e metadados** do dispositivo.
