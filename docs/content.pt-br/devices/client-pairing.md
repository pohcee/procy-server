---
title: "Pareamento e atualização de clientes"
weight: 20
slug: client-pairing
source_hash: f2f4e567af02b26c57afb9d95002e04dfb62dead36c45e4afc6c975ba4eec33e
---
{{< toc >}}

O pareamento instala um cliente com um comando de uma linha. Você cria um código de pareamento, executa o comando gerado no dispositivo,
e o instalador configura o `rport` já com o endereço do servidor, a impressão digital e as credenciais corretas. O mesmo serviço oferece
um script para atualizar os clientes com segurança. No Procy hospedado, o pareamento está sempre ativado. Em um servidor auto-hospedado, você o ativa no
`rportd.conf`. Para os passos na interface web, veja [Adicionar um dispositivo](/docs/devices/install-and-run-a-client/).

![Pareamento: crie um código na interface web, execute o comando de uma linha no dispositivo, o instalador configura o cliente Procy e o cliente se conecta](/docs/images/procy-pairing.svg)

## Como o pareamento funciona {#how-pairing-works}

1. A interface web cria as credenciais do cliente e as deposita no servidor (`POST /pairing`). O servidor
   responde com um código de pareamento e os comandos para Linux e Windows.
2. No dispositivo, o comando baixa `<server>/pairing/<code>`. O servidor retorna um instalador com as
   credenciais, a URL de conexão e a impressão digital do servidor embutidas: um script de shell para `curl` e `wget`,
   PowerShell para `Invoke-WebRequest`.
3. O instalador baixa o pacote do cliente, confere-o com os checksums publicados, grava o `rport.conf`,
   instala o serviço e o inicia. O cliente se conecta.

No Procy hospedado, o servidor é `https://procy.sh`, e os clientes se conectam a `https://connect.procy.sh`.

### Segurança {#security}

- Um código de pareamento dá acesso às credenciais do cliente contidas no instalador. Os códigos têm 20 caracteres aleatórios, funcionam uma vez
  e expiram depois de uma hora (auto-hospedado: `code_ttl`).
- Os códigos ficam na memória. Em um servidor auto-hospedado, reiniciar o `rportd` invalida todos os códigos em aberto.
- As consultas de código que falham têm limite de taxa por endereço IP, e as respostas nunca vão para cache.
- O instalador recusa um pacote cujo checksum não confere.

## Ativar o pareamento (auto-hospedado) {#enable-pairing-self-hosted}

Adicione uma seção `[pairing]` ao `/etc/rport/rportd.conf`:

```toml
[pairing]
  enabled = true
  ## URL base pública do rportd usada nos comandos. O padrão é o [api] base_url
  ## e, sem ele, o esquema e o host de cada requisição.
  url = "https://procy.example.com"
  ## De onde o instalador baixa os pacotes do cliente. Obrigatório.
  downloads_url = "https://procy.example.com/downloads"
  ## Por quanto tempo um código continua válido. O padrão é 1h.
  #code_ttl = "1h"
  ## Um código deixa de funcionar depois do primeiro download. Defina como true para permitir o reúso até ele expirar.
  #allow_code_reuse = false
```

Liste os endereços a que os clientes devem se conectar em `[server] url`. O primeiro é o padrão na interface web.
Endereços não especificados e de loopback (`0.0.0.0`, `127.0.0.1`, `localhost`) nunca são passados aos clientes.

```toml
[server]
  url = ["https://connect.example.com", "http://connect.example.com"]
```

Reinicie o servidor com `sudo systemctl restart rportd.service`. Sirva o `rportd` por
[HTTPS](/docs/self-hosting/securing-rportd-with-https/), já que os instaladores levam credenciais.

Com o pareamento ativado, o `rportd` serve estas rotas:

| Rota | Acesso | Retorna |
| --- | --- | --- |
| `POST /pairing` | administradores da API | um código de pareamento e os comandos para Linux e Windows |
| `GET /pairing/<code>` | qualquer pessoa com o código | o instalador |
| `GET /pairing/update` | qualquer pessoa | o script de atualização do cliente |

A [API de status](/docs/api/) informa `<url>/pairing` como `pairing_url`, então a interface web o encontra sem mais
configuração.

### Servir os pacotes do cliente {#serve-the-client-packages}

O instalador não baixa do GitHub. Ele espera os pacotes do cliente em `downloads_url`, com esta estrutura:

```text
<downloads_url>/rport/stable/VERSION
<downloads_url>/rport/stable/SHA256SUMS
<downloads_url>/rport/stable/rport_linux_<arch>.tar.gz
<downloads_url>/rport/stable/rport_windows_x86_64.zip
```

`VERSION` contém o número da versão e `SHA256SUMS` os checksums dos arquivos compactados. `<arch>` é a saída de
`uname -m`, com `aarch64` como `arm64` e `armv6l`/`armv7l` como `armv6`/`armv7`. Pegue os arquivos na
[página de releases](https://github.com/pohcee/procy-server/releases/latest) e renomeie-os sem a versão. Para
a opção `-t` (instável), publique a mesma estrutura em `rport/unstable/`. Para oferecer o Tacoscript, publique-o em
`<downloads_url>/tacoscript/stable/`.

Qualquer servidor web estático serve, por exemplo uma pasta dentro do `doc_root` do `rportd`.

### Criar um código pela API {#create-a-code-through-the-api}

Você pode criar um código sem a interface web. Você precisa de um administrador e de credenciais de cliente que o servidor
aceite, por exemplo do [endpoint `/clients-auth`](/docs/self-hosting/client-authentication/):

```shell
curl -s -u admin:$TOKEN https://procy.example.com/pairing \
  -H "Content-Type: application/json" \
  --data-raw '{
    "connect_url": "https://connect.example.com",
    "fingerprint": "<FINGERPRINT>",
    "client_id": "client7",
    "password": "<CLIENT_PASSWORD>"
  }'
```

A resposta contém `pairing_code`, `expires` e os comandos em `installers.linux` e `installers.windows`. A
impressão digital aparece em **Configurações → Informações do servidor**.

## Atualizar clientes {#updating-clients}

`GET /pairing/update` retorna o script de atualização do cliente. Execute-o como root no Linux ou como administrador no Windows,
no dispositivo ou como comando remoto. O jeito mais fácil é o item integrado **Client update** da
**Biblioteca de scripts**: execute-o em um dispositivo, em um grupo de clientes ou em todos.

Manualmente no Linux:

```shell
curl -fsSL https://procy.sh/pairing/update -o rport-update.sh && sudo sh rport-update.sh -n -m
```

No Windows:

```powershell
Invoke-WebRequest -UseBasicParsing https://procy.sh/pairing/update -OutFile rport-update.ps1
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1 -m
```

Em um servidor auto-hospedado, use o endereço do seu próprio servidor no lugar de `https://procy.sh`.

Em um dispositivo que tem o [`procy`](/docs/devices/procy-on-a-device/), `procy service update` faz o mesmo: ele baixa
o script de atualização do servidor a partir do qual o dispositivo foi instalado e o executa como o item **Client update** faz.

```shell
procy service update
procy service update --status
```

No Windows, `procy service update` pede direitos de administrador quando você o executa em um terminal. Adicione
`--server https://procy.sh` (ou o endereço do seu próprio servidor) em um dispositivo instalado antes da chegada do `procy`, até a
primeira atualização dele. O item da biblioteca e os comandos acima continuam funcionando como estão.

A página **Dispositivos** considera um cliente desatualizado quando ele é mais antigo que o cliente mais novo da sua frota ou que a
versão publicada no canal estável do seu site de downloads (`<downloads_url>/rport/stable/VERSION`, a que
o script de atualização instala), o que for mais novo. O servidor lê esse arquivo a cada 10 minutos.

A atualização é supervisionada, então uma atualização que falha não deixa um dispositivo inacessível:

1. O script baixa o cliente mais recente, confere-o com o `SHA256SUMS` e faz backup do programa atual,
   do `rport.conf` e do `procy` (se um instalador ou uma atualização o colocou ali). Downloads que falham por causa da
   conexão ou de um erro temporário do servidor são tentados de novo, por até 100 segundos no total. Um arquivo ausente ou um
   checksum errado encerra a atualização na hora; o cliente continua rodando sem alterações.
2. Um supervisor, iniciado separadamente do cliente (uma unidade `systemd-run` no Linux, uma tarefa rodando como SYSTEM no
   Windows), para o cliente, instala a nova versão e o inicia de novo. Quando o novo pacote traz o `procy`, o
   supervisor o instala no mesmo passo, ao lado do cliente (`/usr/local/bin/procy`,
   `C:\Program Files\rport\procy.exe`), a menos que outro programa com esse nome já esteja lá.
3. O novo cliente precisa se conectar ao servidor em até 120 segundos e continuar rodando por mais 20. Se não conseguir, o
   supervisor restaura o programa e a configuração anteriores e reinicia o cliente. Ele também restaura o
   `procy` anterior, ou o remove se o dispositivo não o tinha antes.

Executado como comando remoto, o script retorna assim que o supervisor começa, e o cliente reinicia alguns
segundos depois. O resultado fica em `/var/lib/rport-update/status.json` no Linux e
`C:\Program Files\rport\update\status.json` no Windows, ao lado de um `update.log`. O Windows também registra no
log Aplicativo do Visualizador de Eventos (origem `rport-update`). `status` é `success`, `rolled_back` ou `rollback_failed`.
`procy service update --status` mostra o mesmo resultado, e o código de saída dele distingue os casos (veja
[códigos de saída](/docs/devices/procy-on-a-device/#exit-codes)).

Use `-t` para o canal instável. Para instalar um pacote específico, passe `-z <url or file>` no Linux (`tar.gz`, `deb`
ou `rpm`; defina `PKG_SHA256` para conferi-lo) ou `-pkgUrl <url or file>` no Windows. Execute o script com `-h` para ver todas as
opções.

{{< hint type=note >}}
Versões do Windows anteriores ao Windows 11 e ao Server 2022 não conseguem usar TLS 1.3. Em um servidor auto-hospedado com esses dispositivos, mantenha
`tls_min` em `[api]` no padrão, `"1.2"`. Com `"1.3"`, eles não conseguem baixar o instalador, o script de atualização nem
o cliente.
{{< /hint >}}

## Mover clientes para um novo endereço de servidor (auto-hospedado) {#moving-clients-to-a-new-server-address-self-hosted}

Os clientes se conectam ao `server` do `rport.conf` deles e tentam os `fallback_servers` quando ele está inacessível. Para movê-los
para um novo endereço, por exemplo depois de uma mudança de domínio, mantenha o endereço antigo funcionando até que todos os clientes tenham mudado:

1. Aponte os novos nomes para o servidor e liste-os em `[server] url` no `rportd.conf`, começando pelo que os clientes devem usar
   primeiro. Os outros viram os servidores de fallback dos clientes:

   ```toml
   [server]
     url = ["http://connect.example.com", "http://eu.connect.example.com"]
   ```

   Reinicie o `rportd`. Os novos comandos de instalação passam a usar a primeira URL.
2. Execute o item integrado da biblioteca **Switch server** em alguns clientes de teste e depois no resto. Ele altera só
   `server` e `fallback_servers` na seção `[client]` e reinicia o cliente sob o mesmo supervisor de uma
   atualização: se o cliente não se reconectar em até dois minutos, o `rport.conf` anterior é restaurado. O resultado fica
   no mesmo `status.json`.
3. Acompanhe o andamento. Cada dispositivo mostra o nome de host com que se conectou: **Conectado via** na aba Visão geral do dispositivo,
   `connected_host` na API:

   ```text
   GET /api/v1/clients?fields[clients]=id,name,connected_host,disconnected_at
   ```

   Um cliente mudou quando o `connected_host` dele é um dos novos nomes. Um `connected_host` vazio significa que o cliente
   não se conectou desde que o servidor começou a registrar isso: conte-o como não migrado. Clientes offline mantêm o nome da
   última conexão até voltarem e serem migrados.
4. Mantenha o nome antigo apontando para o servidor até que todos os clientes mostrem um nome novo, mais um período de tolerância para dispositivos que
   raramente ficam online.
