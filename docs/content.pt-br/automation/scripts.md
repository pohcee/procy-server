---
title: "Scripts remotos e a biblioteca de scripts"
weight: 20
slug: scripts
source_hash: 954cdddf1b75c9be00b6c996660b9bc6f8b3b235fd2c5ef414de4083476fd6b4
---
{{< toc >}}

A biblioteca de scripts guarda os comandos e scripts que você executa com frequência, com uma versão para Linux, Windows e macOS de cada um, um
histórico completo de alterações e itens integrados mantidos pelo Procy. Execute um item em uma mistura de dispositivos, e cada dispositivo
executa a versão para o seu SO. Esta página também explica como os scripts rodam em um dispositivo. Ela vale para o Procy hospedado e para
servidores auto-hospedados.

## Itens da biblioteca {#library-entries}

Um **item da biblioteca** tem um nome, uma descrição, tags e uma **implementação** por sistema operacional: Linux, Windows
e macOS. Cada implementação tem o próprio código, a escolha de **Executar como** (auto, comando ou script), o interpretador, o diretório
de trabalho, o tempo limite e a configuração de sudo. Um item precisa de pelo menos uma implementação.

Quando você executa um item, cada dispositivo executa a implementação para o seu SO. Um dispositivo cujo SO não tem implementação é
**ignorado**: nada é enviado a ele, ele aparece como ignorado nos resultados e não conta como falha. Se nenhum
destino tiver uma implementação correspondente, a execução é recusada.

Abra **Comandos → Biblioteca de scripts** no menu para ver todos os itens, com os selos de SO, as tags e a versão. Use a caixa de pesquisa para
filtrar por nome, tag ou tipo.

### Criar e editar um item {#create-and-edit-an-entry}

1. Clique em **Novo item**.
2. Digite um **Nome** (único) e, opcionalmente, uma **Descrição** e tags.
3. Adicione uma aba para cada **Sistema operacional** que você suporta e escreva o código dele. Defina **Interpretador**, **Diretório
   de trabalho**, **Tempo limite (segundos)** e sudo para esse SO. **Remover este SO** descarta uma implementação.
4. Opcionalmente, descreva a alteração em **O que mudou**; isso aparece no histórico.
5. Salve.

Você também pode salvar código a partir da página Executar ou da aba Executar de um dispositivo com **Salvar na biblioteca**; ele é salvo como a
implementação para o SO que você escolher em **Salvar como versão para**.

### Versões e histórico {#versions-and-history}

Cada salvamento cria uma nova **versão** (1, 2, 3, ...). Só a versão mais nova, a **versão ativa**, é executada; as versões mais antigas
ficam guardadas como histórico somente leitura. **Histórico**, no editor do item, lista todas as versões com quem as salvou, quando
e o que mudou. Escolha uma versão para ver as alterações dela ou compará-la com outra, e use **Restaurar esta versão** para
torná-la ativa de novo. Uma restauração salva uma nova versão com o conteúdo antigo, então nada se perde.

Se outra pessoa salvou o item enquanto você o editava, o seu salvamento é recusado e você vê a versão mais nova,
para não sobrescrever a alteração dela por engano.

**Auto-hospedado:** limite quantas versões são guardadas com a seção `[library]` do `rportd.conf`. As duas opções têm padrão `0`
(guardar tudo); a versão ativa e a versão 1 nunca são removidas.

```toml
[library]
  ## Guardar só as N versões mais novas de cada item.
  keep_versions = 20
  ## Remover versões com mais de N dias.
  keep_versions_days = 365
```

### Excluir e restaurar {#delete-and-undelete}

Excluir um item o oculta, mas mantém o histórico dele. Marque **Mostrar excluídos** na página Biblioteca de scripts para ver os itens
excluídos e **Restaurar** um deles. Um item executado por um [agendamento](/docs/automation/schedules/) não pode ser excluído; o
editor lista esses agendamentos em **Usado por**, para que você possa alterá-los ou removê-los antes.

### Itens integrados {#built-in-entries}

O Procy traz alguns itens, marcados como **Integrado**. Eles são somente leitura e atualizados a cada versão do Procy (o histórico
mostra "Updated with Procy _versão_"). Clique em **Duplicar** para fazer a sua própria cópia editável.

| Item | O que faz | Linux | Windows |
| --- | --- | --- | --- |
| **Client update** | Atualiza o cliente para a última versão estável, se for mais nova; reverte se ele não se reconectar. | sh, sudo | PowerShell |
| **OS updates** | Instala todas as atualizações pendentes do SO e reinicia o host se necessário. | sh, sudo, 30 min | PowerShell, 60 min |
| **Restart** | Reinicia o host 1 minuto depois de informar o resultado; recusa em um host que executa o servidor Procy. | sh, sudo | PowerShell |
| **Switch server** | Aponta o cliente para os endereços de conexão do servidor; reverte se ele não se reconectar. | sh, sudo | PowerShell |

O **OS updates** no Linux funciona com apt (Debian, Ubuntu, Proxmox VE), dnf ou yum (família RHEL) e zypper (SUSE). Ele
espera até 10 minutos por atualizações automáticas que já estejam em andamento, respeita pacotes retidos (holds) e mantém os arquivos de
configuração locais. Um `apt-get update` que mantém o bloqueio das listas de pacotes por mais de uma hora é considerado travado e
é interrompido. Quando o espelho não tem mais alguns pacotes (404, comum quando uma versão do SO sai do suporte), a execução
atualiza as listas de pacotes, tenta mais uma vez e então falha com esse motivo: atualize o SO. Quando as listas de pacotes
não podem ser atualizadas por causa de um problema de rede ou de servidor, a execução espera de 30 a 90 segundos e tenta de novo, até 3
vezes no total. Depois disso, ela falha ou, se o apt conseguiu atualizar pelo menos parte das listas, instala o que elas oferecem e informa
isso no resultado. Um
host que executa o servidor Procy nunca é reiniciado automaticamente. O resultado é gravado em
`/var/lib/procy-os-updates/last.json` no dispositivo.
No Windows, a busca por atualizações e o download delas também são tentados até 3 vezes depois de um erro de rede ou de servidor.
A instalação nunca é repetida depois de um erro desses, em nenhum sistema.
Quando a execução termina, o servidor pede ao dispositivo que informe de novo o status das atualizações do SO, para que a lista de dispositivos
mostre o resultado sem esperar a próxima verificação do cliente.

O **Client update** e o **Switch server** primeiro baixam o script de atualização do cliente. Se a conexão falhar ou o servidor
responder com um erro temporário, eles tentam de novo por até 75 segundos, com pausas aleatórias crescentes; a saída informa isso.
O script de atualização faz o mesmo com o pacote do cliente (veja
[Atualizar clientes](/docs/devices/client-pairing/#updating-clients)).

O **Restart** agenda a reinicialização para dali a 1 minuto, para que a execução informe o resultado antes. Execute-o nos dispositivos que mostram
**Reinicialização pendente**: na página Dispositivos, filtre por **Reinicialização pendente**, selecione-os e clique em **Reiniciar**. Um host que
executa o servidor Procy não é reiniciado; duplique o item e defina `FORCE=yes` (Linux) ou `$Force = $true`
(Windows) se for isso mesmo o que você quer. O resultado é gravado em `/var/lib/procy-restart/last.json` no Linux.

Os itens integrados rodam como scripts e usam sudo no Linux, então o dispositivo precisa de **Ativar scripts e comandos remotos** e
**Dar permissão de sudo a scripts e comandos remotos** (opções `-x` e `-s` do instalador).

**Auto-hospedado:** o **Client update** e o **Switch server** baixam o script de atualização do cliente do serviço de pareamento
integrado do seu servidor, então `[pairing] enabled` precisa estar ativado, e o servidor precisa do endereço público dele (`[pairing] url`
ou, senão, `[api] base_url`). Sem isso, a execução é recusada com "enable [pairing] and set its url (or api.base_url)".
O **Switch server** define os endereços listados em `[server] url`. Veja [pareamento de clientes](/docs/devices/client-pairing/).

### Executar um item {#run-an-entry}

* Página **Executar** ou aba **Comandos → Executar** de um dispositivo: escolha **Item da biblioteca**, escolha o item e os destinos e clique em
  **Executar**. A página mostra a versão ativa, os SOs em **Implementado para** e como os destinos se dividem, por
  exemplo "3 Linux, 1 Windows, 1 macOS ignorado". A saída chega ao vivo, como para código digitado.
* **Inserir da biblioteca**, no editor de código, copia uma implementação para o editor, para alterá-la antes de
  executar. Alterar a cópia não altera o item.
* **Agendamentos**: um agendamento pode executar um item; cada execução usa a versão ativa do item naquele momento. Veja
  [agendamentos](/docs/automation/schedules/).

Cada tarefa registra o item, a versão e a implementação de SO que foi executada.

### Itens da biblioteca pela API {#library-entries-through-the-api}

Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/) e o Procy hospedado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Criar um item:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/library/entries" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Disk usage",
    "description": "Shows free space",
    "tags": ["diagnostics"],
    "implementations": {
      "linux":   {"kind": "command", "code": "/usr/bin/df -h", "interpreter": "",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60},
      "windows": {"kind": "script", "code": "Get-PSDrive -PSProvider FileSystem", "interpreter": "powershell",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60}
    }
  }' | jq
```

As chaves de SO são `linux`, `windows` e `darwin` (macOS). `kind` é `auto`, `command` ou `script`.

Executá-lo. O corpo recebe os mesmos destinos e opções dos
[comandos em vários dispositivos](/docs/automation/command-execution/#several-devices) (`client_ids`, `group_ids`, `tags`,
`execute_concurrently`, `abort_on_error`) e retorna uma multitarefa:

```shell
ENTRY_ID=4943d682-7874-4f7a-999c-b4ff5493fc3f
curl -s -u "$CREDS" -X POST "$PROCY/library/entries/$ENTRY_ID/run" \
  -H 'Content-Type: application/json' \
  --data-raw '{"group_ids": ["web-servers"], "execute_concurrently": true}' | jq
```

| Método e caminho | O que faz |
| --- | --- |
| `GET /library/entries` | Lista os itens. Filtros `filter[name]`, `filter[tags]`, `filter[os]`, `filter[builtin]`, `filter[deleted]=true`; `sort`; paginação. |
| `POST /library/entries` | Cria um item (versão 1). |
| `GET /library/entries/{id}` | Um item com as implementações dele. |
| `PUT /library/entries/{id}` | Salva uma nova versão: o item inteiro mais `base_version`; `409 Conflict` se essa não for a versão ativa. `message` opcional. |
| `DELETE /library/entries/{id}` | Exclui. `409` com os agendamentos que o usam, se houver. |
| `POST /library/entries/{id}/undelete` | Restaura um item excluído. |
| `GET /library/entries/{id}/used-by` | Os agendamentos que executam o item. |
| `GET /library/entries/{id}/versions` | As versões (metadados). |
| `GET /library/entries/{id}/versions/{n}` | O conteúdo de uma versão. |
| `POST /library/entries/{id}/versions/{n}/restore` | Restaura a versão `n` como uma nova versão (envie `base_version`). |
| `POST /library/entries/{id}/run` | Executa nos dispositivos. |

Os endpoints mais antigos `/library/scripts` e `/library/commands` ainda funcionam, como visões de itens com uma implementação
principal, mas estão obsoletos. Use `/library/entries` para scripts novos.

## Como os scripts rodam em um dispositivo {#how-scripts-run-on-a-device}

O código roda como **script** quando você escolhe script, ou quando o modo auto vê várias linhas ou uma linha `#!`. O dispositivo:

1. grava o script em um arquivo temporário com nome aleatório em `{data_dir}/scripts` (no Linux, normalmente
   `/var/lib/rport/scripts`),
2. executa-o com o interpretador, por exemplo `sh /var/lib/rport/scripts/f68a779d-....sh`, ou
   `powershell -executionpolicy bypass -file C:\...\f68a779d-....ps1` no Windows,
3. exclui o arquivo, tenha o script dado certo ou não.

### Execução de scripts {#scripts-execution}

Os scripts precisam que tanto os comandos remotos quanto os scripts remotos estejam ativados no `rport.conf` do dispositivo. A opção do instalador
**Ativar scripts e comandos remotos** (`-x`) ativa os dois.

```toml
[remote-commands]
  enabled = true

[remote-scripts]
  enabled = true
```

Os scripts não são conferidos com a lista de comandos permitidos (veja
[proteger o seu ambiente](/docs/automation/command-execution/#securing-your-environment)), então desative
`[remote-scripts]` em um dispositivo que só deve executar comandos permitidos.

### Personalizar um interpretador {#customizing-an-interpreter}

O interpretador padrão é `/bin/sh` no Linux e no macOS (ou o interpretador da linha `#!` do script) e `cmd` no
Windows. Outros valores:

* `powershell` no Windows.
* `tacoscript` no Linux e no Windows (veja [abaixo](#tacoscript)).
* Um caminho absoluto para um interpretador à sua escolha, como `/usr/local/bin/zsh` ou
  `C:\Program Files\PowerShell\7\pwsh.exe`. No Linux e no macOS, ele precisa aceitar `-c`. No Windows, se o caminho contiver
  "powershell" (com qualquer combinação de maiúsculas e minúsculas), `-Noninteractive -executionpolicy bypass -File` é adicionado para você.
* Um **alias** definido no dispositivo, na seção `[interpreter-aliases]` do `rport.conf`. O alias também pode definir a
  codificação de entrada e de saída:

  ```toml
  [interpreter-aliases]
    pwsh7 = 'C:\Program Files\PowerShell\7\pwsh.exe'
    pwsh7enc = ['C:\Program Files\PowerShell\7\pwsh.exe', 'windows-1252', 'cp437']
    bash = 'C:\Program Files\Git\bin\bash.exe'
  ```

  Depois, envie `pwsh7` como interpretador.

### Executar um script pela API {#run-a-script-through-the-api}

Envie o script codificado em base64. Em um dispositivo:

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/scripts" \
  -H 'Content-Type: application/json' \
  --data-raw "{
    \"script\": \"$(base64 -w0 ./check.sh)\",
    \"interpreter\": \"/bin/bash\",
    \"cwd\": \"/tmp\",
    \"is_sudo\": false,
    \"timeout_sec\": 60
  }" | jq
```

A resposta contém o ID da tarefa; busque o resultado com
`GET /clients/{client_id}/commands/{job_id}`, como para os [comandos](/docs/automation/command-execution/#one-device).

Em vários dispositivos, `POST /scripts` recebe os mesmos campos mais `client_ids`, `group_ids` ou `tags`,
`execute_concurrently` e `abort_on_error`, e retorna uma multitarefa (`GET /commands/{job_id}`). Para a saída ao vivo,
use o endpoint WebSocket `/api/v1/ws/scripts`.

Por padrão, as requisições da API são limitadas a 10 KB (`[api] max_request_bytes` em servidores auto-hospedados). Para um script
mais longo, salve-o como item da biblioteca e execute o item: essa requisição continua pequena, por mais longo que o script seja.

### Tacoscript {#tacoscript}

O [Tacoscript](https://github.com/openrport/tacoscript) executa scripts em um formato parecido com os states do SaltStack no Linux e no
Windows, sem precisar de outras ferramentas: condições sobre códigos de saída, arquivos e características do host, instalação de pacotes, criação de arquivos,
dependências entre tarefas e variáveis. Instale-o no dispositivo (opção do instalador **Instalar o Tacoscript junto com
o cliente Procy**, `-i`) e use `tacoscript` como interpretador:

```yaml
# Imprime a data atual.
date command:
  cmd.run:
    - names:
      - date
```
