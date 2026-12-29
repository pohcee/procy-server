---
title: "Executar comandos remotos em dispositivos"
weight: 10
slug: command-execution
source_hash: f8b29aa28f00e184db3b731c9da5e8ccb46f0ded55913811305bb2f859661699
---
{{< toc >}}

Execute um comando ou um script em um ou em muitos dispositivos e veja a saída de cada dispositivo à medida que chega. Isso funciona no Procy
hospedado e em servidores auto-hospedados. O comando e a saída dele passam pela conexão que o dispositivo já mantém;
nenhum túnel é necessário.

![Executar comandos: você envia um comando para um grupo de clientes; o servidor cria uma tarefa por cliente; cada cliente confere o comando com as próprias regras, executa-o e devolve o resultado](/docs/images/procy-commands.svg)

Cada execução é uma **multitarefa** (multi-job): o servidor cria uma **tarefa** (job) por dispositivo, cada dispositivo confere o comando com as
próprias regras, executa-o e devolve o código de saída, a saída padrão e a saída de erro padrão.

## Antes de começar {#before-you-start}

* O dispositivo precisa permitir comandos remotos. Ao instalar um cliente pela interface web, marque **Ativar scripts e comandos
  remotos** (opção `-x` do instalador). Sem ela, o dispositivo recusa comandos com "remote commands
  execution is disabled". Para executar coisas como root no Linux, marque também **Dar permissão de sudo a scripts e comandos remotos**
  (`-s`). Veja [proteger o seu ambiente](#securing-your-environment) para alterar isso depois.
* O seu grupo de usuários precisa da permissão **commands** (veja [permissões](/docs/hosted/permissions-model/)).

## Executar pela interface web {#run-from-the-web-interface}

Abra **Comandos → Executar** no menu para executar em vários dispositivos, ou a página de um dispositivo, aba **Comandos → Executar**, para aquele dispositivo.

1. **Destinos** (só na página Executar): escolha **Dispositivos**, **Grupos** ou **Tags** e adicione destinos. Com tags, escolha
   se um dispositivo precisa ter **Todas as tags** ou **Qualquer tag**. A contagem ao lado de Destinos mostra quantos dispositivos correspondem.
2. Escolha **Código** para digitar algo, ou **Item da biblioteca** para executar um [item da biblioteca](/docs/automation/scripts/) salvo.
3. Digite o comando ou o script. **Executar como** decide como ele é enviado:
   * **auto** (padrão): uma única linha é executada como comando; várias linhas, ou uma primeira linha começando com `#!`, são executadas como
     script.
   * **comando**: enviado como uma única linha de comando. O dispositivo o confere com a lista de comandos permitidos dele.
   * **script**: gravado em um arquivo temporário no dispositivo e executado com o interpretador. Os scripts não estão sujeitos
     à lista de comandos permitidos.
4. **Opções**:
   * **Interpretador**: **Padrão** (`/bin/sh`, ou a linha `#!` do script; `cmd.exe` no Windows), **Bash**,
     **PowerShell (Windows)**, **cmd.exe (Windows)** ou **Tacoscript**. Você também pode digitar o caminho de um interpretador ou um
     [alias de interpretador](/docs/automation/scripts/#customizing-an-interpreter).
   * **Diretório de trabalho**: onde ele roda, como `/var/www`.
   * **Tempo limite (segundos)**: por quanto tempo o dispositivo acompanha o comando (padrão 300 na interface web). Depois do
     tempo limite, o resultado é informado como `unknown`, mas o comando continua rodando no dispositivo.
   * **Executar com sudo (somente Unix)**: executa-o por meio de `sudo -n`. O dispositivo precisa de uma regra de sudo correspondente.
   * **Interromper em caso de erro**: para no primeiro dispositivo que falhar, quando os dispositivos executam um depois do outro.
5. Clique em **Executar em _N_ dispositivos** (ou em **Executar** na página de um dispositivo).

Os resultados aparecem por dispositivo à medida que chegam, com o status, o código de saída e a saída. **Executar de novo os que falharam** executa a mesma
coisa de novo nos dispositivos que falharam, e **Baixar a saída** salva toda a saída em um arquivo. Se alguns dispositivos recusaram
a execução como comando por causa da lista de permitidos, a página oferece **Executar como script neles**.

**Salvar na biblioteca** guarda o código como um [item da biblioteca](/docs/automation/scripts/) (dê um nome a ele antes). Na
aba Executar de um dispositivo, **Agendamento** transforma o código em um [agendamento](/docs/automation/schedules/) para esse dispositivo.

As execuções anteriores ficam listadas em **Execuções recentes** na página Executar; abra uma para ver o resultado de cada dispositivo.

## Executar pela API {#run-through-the-api}

Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/) e o Procy hospedado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Um dispositivo {#one-device}

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{"command": "/usr/bin/uptime", "timeout_sec": 30}' | jq
```

A resposta contém o ID da tarefa (`jid`). Busque o resultado com ele:

```shell
JOB_ID=f72b69fd-f418-40c3-ab62-4ce2c2022c58
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID/commands/$JOB_ID" | jq
```

```json
{
  "data": {
    "jid": "f72b69fd-f418-40c3-ab62-4ce2c2022c58",
    "status": "successful",
    "client_id": "my-client",
    "command": "/usr/bin/uptime",
    "interpreter": "/bin/sh",
    "started_at": "2026-11-25T15:30:12.934238782Z",
    "finished_at": "2026-11-25T15:30:12.937267522Z",
    "created_by": "you@example.com",
    "timeout_sec": 30,
    "result": {
      "stdout": " 15:30:12 up 12 days,  3:04,  0 users,  load average: 0.01, 0.03, 0.00\n",
      "stderr": ""
    }
  }
}
```

`GET /clients/{client_id}/commands` lista as tarefas anteriores do dispositivo.

### Vários dispositivos {#several-devices}

`POST /commands` recebe os destinos e as opções no corpo:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "command": "/usr/bin/uptime",
    "client_ids": ["client-1", "client-2"],
    "group_ids": ["web-servers"],
    "timeout_sec": 30,
    "execute_concurrently": true
  }' | jq
```

A resposta contém o ID da multitarefa. `GET /commands/{job_id}` retorna a multitarefa com a tarefa de cada dispositivo em
`jobs`; `GET /commands/{job_id}/jobs` lista só as tarefas. `GET /commands` lista as multitarefas anteriores.

Campos do corpo:

`command` (obrigatório)
: A linha de comando.

`client_ids`, `group_ids`
: Dispositivos e [grupos de clientes](/docs/devices/client-groups/) em que executar. Você pode combiná-los.

`tags`
: Em vez de IDs, executa em dispositivos por tag: `{"tags": ["linux", "berlin"], "operator": "AND"}` (`AND` ou `OR`).
  Não combine com `client_ids` nem com `group_ids`.

`interpreter`, `cwd`, `is_sudo`
: Como na interface web.

`timeout_sec`
: Por quanto tempo cada dispositivo acompanha o comando. O padrão é o `run_remote_cmd_timeout_sec` do servidor (60 segundos).

`execute_concurrently`
: `true` executa em todos os dispositivos ao mesmo tempo. O padrão `false` executa um depois do outro.

`abort_on_error`
: Com execuções sequenciais, para no primeiro dispositivo que falhar (padrão `true`). Não tem efeito com
  `execute_concurrently: true`.

Para executar um script em vez de um comando, use os endpoints de script descritos em
[scripts e a biblioteca](/docs/automation/scripts/#run-a-script-through-the-api). Para acompanhar a saída ao vivo, use o
endpoint WebSocket `/api/v1/ws/commands`; veja a [referência da API](/docs/api/).

## Proteger o seu ambiente {#securing-your-environment}

Um comando roda com o usuário com que o cliente Procy roda. No Linux, é o usuário sem privilégios `rport` (nunca execute o
cliente como root); no Windows, o cliente roda como uma conta de serviço com direitos administrativos.

O que um dispositivo aceita é definido no próprio `rport.conf` dele, então uma conta do servidor comprometida ou descuidada não pode sobrepor isso.
A seção `[remote-commands]`:

```toml
[remote-commands]
  ## Ativa ou desativa os comandos remotos (e os scripts).
  enabled = true

  ## Os comandos que correspondem a uma destas expressões regulares são permitidos. Use caminhos completos.
  allow = ['^/usr/bin/.*', '^/usr/local/bin/.*', '^C:\\Windows\\System32\\.*']

  ## Os comandos que correspondem a uma destas são recusados. O padrão recusa pipes, redirecionamentos e encadeamentos de comandos.
  deny = ['(\||<|>|;|,|\n|&)']

  ## Qual lista é aplicada primeiro.
  order = ['allow', 'deny']

  ## O máximo de saída lido, para stdout e stderr cada um, em bytes (padrão 4 MB).
  send_back_limit = 4194304
```

O resultado armazenado de um comando tem no máximo cerca de 240 KB, qualquer que seja o `send_back_limit`: uma saída mais longa é cortada, e o
resultado avisa isso. Para obter mais, grave a saída em um arquivo e baixe o arquivo.

`order` funciona assim:

* `['allow', 'deny']` (padrão): um comando precisa corresponder a uma entrada de `allow` e não pode corresponder a uma entrada de `deny`.
* `['deny', 'allow']`: um comando que corresponde a uma entrada de `deny` é recusado, a menos que também corresponda a uma entrada de `allow`;
  o que não corresponde a nenhuma das duas é permitido. Por exemplo, `deny = ['.*']` com `allow = ['zip$']` permite só comandos
  terminados em `zip`.

A opção **Ativar scripts e comandos remotos** do instalador define `allow = ['.*']` e `deny = []`, o que permite
tudo. Restrinja isso se um dispositivo só deve executar comandos conhecidos, por exemplo:

```toml
allow = [
  '^/usr/bin/.*',
  '^/usr/local/bin/.*',
  '^sudo -n .*'
]
```

No Windows, por exemplo:

```toml
allow = [
  '^C:\\Windows\\System32\\.*',
  '^C:\\Users\\Administrator\\scripts\\.*\.bat'
]
```

Com uma lista de permitidos como esta, envie os comandos com o caminho completo. Os scripts não são conferidos com a lista de permitidos;
desative-os com `[remote-scripts] enabled = false` se um dispositivo só deve executar comandos permitidos. Reinicie o
cliente depois de alterar o `rport.conf`.
