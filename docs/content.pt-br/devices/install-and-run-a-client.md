---
title: "Adicionar um dispositivo: instalar o cliente Procy"
weight: 10
slug: install-and-run-a-client
source_hash: f4bd826a95c2ea743ad085824be75d37e4df83397bb7639c96fb486a3668798f
---
{{< toc >}}

Um dispositivo entra no Procy quando o cliente Procy (`rport`) roda nele e se conecta ao seu servidor. Esta página mostra como
instalar o cliente: com o instalador de uma linha da interface web no Linux e no Windows, ou manualmente no macOS
e em outros sistemas. Ela vale para o Procy hospedado e para servidores auto-hospedados.

## Com o instalador (Linux e Windows) {#with-the-installer-linux-and-windows}

A interface web cria as credenciais do dispositivo e entrega a você um comando de uma linha que instala e configura o
cliente. Isso se chama [pareamento](/docs/devices/client-pairing/). No Procy hospedado, funciona sem configuração. Em um
servidor auto-hospedado, [ative o pareamento](/docs/devices/client-pairing/#enable-pairing-self-hosted) primeiro.

1. Abra **Dispositivos** e escolha **Adicionar dispositivo**.
2. Digite um **ID** para o dispositivo, ou mantenha o gerado, e uma **Senha** de pelo menos 12 caracteres (letras,
   dígitos e `_ + - . :`), e confirme.
3. Na caixa de diálogo **Instalar cliente**, escolha a URL de conexão que o dispositivo deve usar. No Procy hospedado, mantenha
   `https://connect.procy.sh`.
4. Escolha as [opções do instalador](#installer-options).
5. Copie o comando para o sistema do dispositivo e execute-o no dispositivo.

No Linux, como root ou com `sudo`:

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

No Windows, no PowerShell como Administrador:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

O instalador verifica se o dispositivo alcança o servidor, baixa e confere o cliente, grava a configuração dele,
instala-o como serviço e o inicia. Problemas de conexão e erros temporários do servidor são tentados de novo por um curto
período; se o servidor continuar fora de alcance, o instalador para e avisa. Alguns
segundos depois, o dispositivo aparece na página **Dispositivos**.

O comando contém um código que funciona uma vez e expira depois de uma hora. Se o download do instalador falhar (por
exemplo com "error: 404" para um código já usado ou expirado), nada é executado. Para obter um código novo, abra **Configurações → Credenciais
de dispositivo**, encontre o ID do dispositivo e escolha **Instalar cliente** no menu de ações dele.

No Procy hospedado, e em qualquer servidor com Postgres, a senha é armazenada só como hash, então não pode ser mostrada de novo depois que
a caixa de diálogo **Adicionar dispositivo** é fechada. **Instalar cliente** então oferece **Gerar uma nova senha**: ela substitui a
senha da credencial por uma nova, mostra-a uma vez e cria o comando de instalação com ela. Um dispositivo que já
usa a senha antiga continua conectado até o próximo login (uma reconexão ou uma reinicialização) e depois para de se conectar até
você reinstalar o cliente com o novo comando ou colocar a nova senha na configuração `auth` dele. A
[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api) faz o mesmo com
`POST /clients-auth/{id}/password`.

{{< hint type=note >}}
Cada conjunto de credenciais é destinado a um único dispositivo. Para adicionar outro dispositivo, escolha **Adicionar dispositivo** de novo.
{{< /hint >}}

### Opções do instalador {#installer-options}

| Opção | Flag | O que faz |
| --- | --- | --- |
| Ativar scripts e comandos remotos | `-x` | Permite que o Procy execute qualquer [comando ou script](/docs/automation/command-execution/) no dispositivo. Sem ela, os comandos remotos ficam desativados. |
| Dar permissão de sudo a scripts e comandos remotos | `-s` | Só Linux. Permite que o usuário do cliente execute qualquer coisa com `sudo` (`/etc/sudoers.d/rport-all-cmd`). |
| Ativar a transferência de arquivos | `-r` | Permite [enviar arquivos](/docs/automation/file-reception/) ao dispositivo. |
| Ativar permissão de sudo para a transferência de arquivos | `-b` | Só Linux. Permite que os arquivos recebidos sejam gravados em qualquer lugar. Precisa de `-r`. |
| Instalar o Tacoscript junto com o cliente Procy | `-i` | Instala também o Tacoscript, um interpretador de scripts. |

{{< hint type=note >}}
No Linux, o instalador atualmente ignora `-r` e `-b`: a recepção de arquivos fica ativada, sem permissão de sudo, depois de qualquer instalação.
O [script de atualização](/docs/devices/client-pairing/#updating-clients) aplica as duas flags. No Windows, a recepção de arquivos
só fica ativada com `-r`.
{{< /hint >}}

O instalador para Linux também aceita `-g <tag>` (adicionar uma tag), `-a <user>` (executar o cliente como outro usuário que não `rport`),
`-l` (SELinux), `-d` (um ID aleatório em vez de `/etc/machine-id`) e `-u` (desinstalar). Execute `sh rport-installer.sh -h`
para ver a lista completa.

### O que o instalador configura {#what-the-installer-sets-up}

| | Linux | Windows |
| --- | --- | --- |
| Programa | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| Configuração | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| Log | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Serviço | `rport` (systemd ou OpenRC) | `rport` |
| Roda como | o usuário `rport` | Local System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, no `PATH` do sistema |
| Configurações dele | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

Os instaladores das versões do cliente que incluem o `procy` também o colocam ao lado do cliente, para que você possa verificar, reiniciar e
atualizar o cliente no dispositivo com `procy service` (veja [procy em um dispositivo](/docs/devices/procy-on-a-device/)).
O `procy.json` guarda o endereço de pareamento que o `procy service update` usa, e nenhuma credencial. Se `/usr/local/bin/procy`
já for outro programa, o instalador o deixa como está e avisa. Instalar o `procy` desse jeito não faz login de
ninguém.

Ele também grava um [arquivo de atributos](/docs/devices/attributes/) com a cidade e o país do dispositivo como rótulos e, no
Debian, no Ubuntu e no SUSE, as regras de sudo de que o cliente precisa para ler o [status das atualizações](/docs/devices/supervising-update-status/).

Para manter os clientes atualizados, veja [Atualizar clientes](/docs/devices/client-pairing/#updating-clients).

## Manualmente (macOS e outros sistemas) {#by-hand-macos-and-other-systems}

O instalador cobre Linux e Windows. No macOS, no FreeBSD ou em um sistema sem o instalador, instale o cliente
manualmente. Você precisa de:

- a **URL de conexão**: `https://connect.procy.sh` no Procy hospedado, ou o `[server] url` do seu servidor;
- a **impressão digital** do servidor, mostrada em **Configurações → Informações do servidor**;
- um **ID de cliente e uma senha**: crie-os em **Configurações → Credenciais de dispositivo** com **Adicionar credencial**.

Os pacotes do cliente para todos os sistemas estão na [página de releases](https://github.com/pohcee/procy-server/releases/latest).

### macOS {#macos}

Baixe o cliente e crie os diretórios dele:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

Defina o servidor, as credenciais e a impressão digital na configuração:

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

Teste primeiro em primeiro plano:

```shell
sudo rport -c /etc/rport/rport.conf
```

Ele não imprime nada quando funciona, e o dispositivo aparece na interface web. Pare-o com Ctrl+C.

O cliente deve rodar com um usuário próprio, não como root nem como o usuário embutido `daemon`. Crie um usuário de sistema
`rport`:

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

Instale e inicie o serviço com o `procy`, que primeiro verifica se o `rport.conf` tem um servidor e credenciais:

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

As versões anteriores à chegada do `procy` não têm `procy` no arquivo compactado. Nesse caso, instale e inicie o serviço com o próprio
`rport`:

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

A primeira coluna mostra o ID do processo quando o cliente está rodando, por exemplo `9942 0 rport`. Um `-` no lugar significa que o
serviço está instalado, mas o cliente não consegue iniciar. A causa mais comum é o usuário `rport` não conseguir gravar no diretório
de log. Para ver o erro, defina `StandardOutPath` e `StandardErrorPath` em `/Library/LaunchDaemons/rport.plist` como
arquivos em `/tmp` e recarregue:

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

O serviço inicia com o sistema. `procy service restart` e `procy service logs` reiniciam o cliente e mostram o
log dele. O macOS ainda não tem script de atualização: para atualizar o cliente, substitua `rport` (e `procy`) pelos arquivos de um
arquivo compactado mais novo e reinicie o serviço.

### Outros sistemas {#other-systems}

Em outros sistemas, baixe o arquivo compactado para o seu sistema e arquitetura na
[página de releases](https://github.com/pohcee/procy-server/releases/latest), copie `rport` para um diretório do PATH e
parta do `rport.example.conf` incluído: defina `server`, `auth` e `fingerprint` na seção `[client]`.
Se o arquivo compactado tiver o `procy` (no FreeBSD, por exemplo), copie-o para junto do `rport`, crie um usuário de sistema `rport` e execute
`procy service install --config <config file>`: ele registra o serviço, rodando como o usuário `rport`, e
o inicia. Sem o `procy`, `rport --service install -c <config file>` o registra como serviço onde o sistema
suporta isso.

## O que o dispositivo aceita {#what-the-device-accepts}

Por padrão, um dispositivo aceita todas as conexões que o Procy pode fazer com ele. A seção `[connections]` do `rport.conf` dele
pode recusar dois tipos:

```toml
[connections]
  ## Conexões que o próprio servidor Procy faz: terminal, área de trabalho, arquivos e páginas web no site, unidades
  ## (procy mount), portas públicas e versões mais antigas do procy. Essas podem ser lidas no servidor.
  #accept_from_server = true
  ## Pessoas que usam o procy no próprio computador. As conexões delas são criptografadas até este dispositivo.
  #accept_people = true
```

Reinicie o cliente depois de uma alteração.

**`accept_from_server = false`** recusa o que o próprio servidor Procy faz: o terminal, a área de trabalho
remota e os arquivos do site, as [unidades](/docs/remote-access/drives/), os [túneis de porta](/docs/remote-access/managing-tunnels/),
incluindo os `remotes` do próprio dispositivo, e as conexões `procy` que não seriam criptografadas até o dispositivo. As pessoas ainda
se conectam com `procy ssh`, `procy rdp` e `procy forward`, com criptografia do computador delas até o dispositivo.

**`accept_people = false`** recusa o [`procy`](/docs/remote-access/connecting-with-procy/) nos computadores das pessoas:
`forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` e `rdp`, também em scripts com um token de API. O site, as unidades
e os túneis continuam funcionando, a menos que `accept_from_server` também seja `false`.

- **Comandos, scripts e recepção de arquivos não são afetados.** Eles são a forma de gerenciar o dispositivo, não conexões com
  ele, e têm configurações próprias.
- **`tunnel_allowed` vale para os dois**, como antes: o que é aceito ainda só pode alcançar os destinos que ele lista.
- **Os `remotes` do próprio dispositivo precisam de `accept_from_server`.** Com `accept_from_server = false`, o cliente os ignora,
  registra `remotes are ignored: [connections] accept_from_server = false` e se conecta sem eles.
- **O dispositivo impõe isso.** Ele rejeita uma conexão que não aceita, faça o servidor o que fizer. O servidor
  também conhece as configurações e recusa logo de início, com uma mensagem que diz o que funciona no lugar.

A página do dispositivo mostra o que ele aceita: "Aceita conexões de: O servidor Procy" e "Pessoas com o procy", cada um com
sim ou não. Clientes mais antigos não têm essas configurações e aceitam os dois; a página deles não mostra nada.

Quando um dispositivo não aceita o servidor, o site diz "NAME não aceita conexões feitas pelo servidor do Procy, então o site não pode abrir um terminal, uma área de trabalho ou arquivos nele. No seu computador: …", com o caminho alternativo: `procy ssh NAME`,
ou `procy rdp NAME` para um dispositivo Windows. Nada no Windows precisa de SSH.

**Para deixar de fora um servidor Procy sob o controle de outra pessoa**, defina os dois como `false`. Do contrário, um servidor poderia garantir
a chave de uma pessoa escolhida por ele mesmo. Uma lista de chaves de pessoas que o dispositivo aceita independentemente do que o servidor diz
(`people_keys`) ainda não está disponível. Com os dois em `false`, restam apenas comandos, scripts e recepção de arquivos.

### Conexões que sobrevivem a uma interrupção {#connections-that-survive-a-break}

A conexão `procy` de uma pessoa (`ssh`, `scp`, `rsync`, `rdp`, `forward`) continua depois de uma breve interrupção do caminho: uma
reinicialização ou atualização do servidor Procy, ou uma mudança de rede de qualquer um dos lados. O aplicativo vê uma pausa e depois
continua; nada se perde nem se repete. Enquanto isso, o dispositivo mantém aberta a conexão com o serviço (sshd, RDP, …).
Três configurações em `[connections]` controlam isso:

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** desativa o recurso com `false`. As conexões então terminam em uma interrupção, como antes.
- **`resume_hold`** é por quanto tempo o dispositivo mantém uma conexão cujo caminho caiu, de `10s` a `10m`. Depois disso, ele
  fecha a conexão com o serviço.
- **`resume_memory`** é o máximo de memória para os dados de todas essas conexões, de `1MiB` a `4GiB`. Acima disso, as novas
  conexões ainda funcionam, mas terminam na próxima interrupção. Um dispositivo pequeno pode definir `'8MiB'`.

Um valor que não pode ser usado não impede o cliente de rodar: ele registra o erro e usa o padrão. Reinicie o cliente depois de
uma alteração.

Enquanto uma conexão desse tipo está aberta, o dispositivo verifica a conexão com o servidor a cada 5 segundos e a considera perdida
depois de 20 segundos sem receber nada. Enquanto mantém uma conexão cujo caminho caiu, ele se conecta de novo em até 5
segundos. Uma conexão mantida é fechada em cerca de 15 segundos quando a pessoa perdeu o acesso ao dispositivo. Quando a
pessoa saiu durante a interrupção, ninguém pode continuá-la, e ela é fechada ao fim do tempo de espera.

O que isso não cobre: uma reinicialização do cliente, ou do `procy` da pessoa, encerra as conexões, como antes. É preciso ter um
cliente, um servidor e um `procy` que suportem o recurso; com uma versão mais antiga, as conexões funcionam como antes.

## Verificar a conexão {#check-the-connection}

Se o dispositivo não aparecer:

- Veja o log do cliente (consulte a tabela acima).
- Verifique se o dispositivo alcança o servidor. Para o Procy hospedado, veja
  [Requisitos de rede](/docs/hosted/network-requirements/#checking-from-a-device).
- Verifique se as credenciais ainda existem em **Configurações → Credenciais de dispositivo** e se nenhum outro dispositivo as usa.

## Remover um dispositivo {#remove-a-device}

1. No dispositivo, desinstale o cliente: execute `procy service uninstall` (no Windows, ele pede direitos de
   administrador), ou no Linux o instalador com `-u`; em outros sistemas sem o `procy`, execute
   `rport --service uninstall` e apague os arquivos. O login de uma pessoa no `procy` do dispositivo permanece.
2. Na interface web, exclua o dispositivo e as credenciais dele em **Configurações → Credenciais de dispositivo**. Um dispositivo cujas
   credenciais ainda existem pode se conectar de novo.
