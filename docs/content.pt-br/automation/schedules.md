---
title: "Agendamentos: tarefas recorrentes com cron"
weight: 30
slug: schedules
source_hash: 64fabf3bf4ae79bd54c0a328a3d9c01300f688b5cd5ad606981e41762b824635
---
{{< toc >}}

Um agendamento executa um comando, um script ou um [item da biblioteca](/docs/automation/scripts/#library-entries) em um conjunto de
dispositivos em horários fixos, escritos como uma expressão cron. Ele também pode executar um
[backup](/docs/devices/backups/). Use-o para trabalhos recorrentes, como atualizações do sistema operacional,
atualizações do cliente ou limpezas. Esta página vale para o Procy hospedado e para servidores auto-hospedados.

Uma execução agendada funciona como uma execução pela página Executar: os dispositivos precisam ter os comandos remotos (e, para scripts, os scripts
remotos) ativados; veja [executar comandos](/docs/automation/command-execution/#before-you-start). O seu grupo de usuários precisa
da permissão **scheduler** (veja [permissões](/docs/hosted/permissions-model/)).

## Criar um agendamento {#create-a-schedule}

Abra **Comandos → Agendamentos** no menu e clique em **Novo agendamento**.

1. **Nome do agendamento**, por exemplo "Limpeza noturna".
2. **Expressão cron**: quando executar; veja [expressões cron](#cron-expressions).
3. **Destinos**: **Dispositivos**, **Grupos** ou **Tags**, como na página Executar. Grupos e tags são resolvidos a cada
   execução, então os dispositivos adicionados a um grupo depois são incluídos.
4. **O que executar**:
   * **Código**: digite um comando ou script (ou use **Inserir da biblioteca** para partir de um item) e defina
     **Interpretador**, **Diretório de trabalho**, **Tempo limite (segundos, 0 = padrão do servidor)** e sudo. Com **Executar como** em
     auto, um único comando com caminho completo (como `/usr/bin/uptime`) é executado como comando, todo o resto como script.
   * **Item da biblioteca**: escolha um item. O formulário mostra a **Versão ativa** dele e, em **Implementado para**, os SOs que ele cobre.
     Cada execução usa a versão ativa do item naquele momento, e cada dispositivo executa a implementação para o seu SO;
     o item define o interpretador, o diretório de trabalho, o tempo limite e o sudo.
   * **Backup**: escolha um backup, ou o backup de um perfil de dispositivos para todos os dispositivos do perfil. O
     backup diz o que é copiado e de qual dispositivo, então não há destinos. Só administradores criam ou alteram esses
     agendamentos.
5. Opções:
   * **Um dispositivo por vez**: executa nos dispositivos um depois do outro, em vez de em todos ao mesmo tempo.
   * **Interromper em caso de erro**: com um dispositivo por vez, para no primeiro dispositivo que falhar.
6. Salve.

Para agendar código para um único dispositivo, escreva-o na aba **Comandos → Executar** do dispositivo e clique em **Agendamento**. A aba
**Comandos → Agendamentos** de um dispositivo lista os agendamentos que o têm como destino.

{{< hint type=tip >}}
Para manter uma frota atualizada, agende os itens integrados **OS updates** e **Client update**. Cada um é um único item
com uma implementação para Linux e outra para Windows, então um único agendamento cobre os dois. Para distribuir em etapas, crie um agendamento
por grupo (por exemplo, primeiro um grupo de teste, o resto um dia depois).
{{< /hint >}}

## Expressões cron {#cron-expressions}

A expressão tem cinco campos: minuto, hora, dia do mês, mês e dia da semana.

| Expressão | Executa |
| --- | --- |
| `*/15 * * * *` | a cada 15 minutos |
| `0 3 * * *` | todos os dias às 03:00 |
| `30 2 * * 0` | aos domingos às 02:30 |
| `0 6 1 * *` | no dia primeiro de cada mês às 06:00 |
| `@daily`, `@hourly`, `@weekly`, `@monthly` | no início de cada dia, hora, semana ou mês |
| `@every 6h` | a cada 6 horas |

Os horários estão no fuso horário do servidor, a menos que a expressão indique outro (veja [fusos horários](#time-zones)).
O Procy hospedado roda em UTC.

### Fusos horários {#time-zones}

Cada agendamento pode ser executado no seu próprio fuso horário. Coloque `CRON_TZ=` e o nome do fuso antes da expressão:

| Expressão | Executa |
| --- | --- |
| `CRON_TZ=America/Chicago 30 4 * * 2,4,6` | às terças, quintas e sábados às 04:30, no horário de Chicago |
| `CRON_TZ=Europe/Berlin 0 3 * * *` | todos os dias às 03:00, no horário de Berlim |

Use um nome do [banco de dados de fusos horários](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones), como
`America/Chicago`. Os horários seguem o horário de verão desse fuso. `TZ=` também funciona. Um fuso desconhecido é
recusado ao salvar. Em um cluster, cada execução começa uma única vez.

Um agendamento não inicia uma nova execução enquanto a execução anterior ainda está em andamento; essa execução é ignorada. Para um item
da biblioteca, "ainda em andamento" é avaliado pelo maior tempo limite entre as implementações do item.

## Acompanhar os resultados {#watch-the-results}

A página Agendamentos mostra a última execução de cada agendamento: **Bem-sucedido**, **Falhou em parte**, **Falhou**, **Em execução**,
**Ignorado** ou **Nenhum dispositivo**, com quantos dispositivos tiveram sucesso. Clique no ícone de histórico para ver o **Histórico de execuções**: todas as execuções,
das mais recentes para as mais antigas; abra uma para ver o resultado e a saída de cada dispositivo. As execuções agendadas também aparecem no histórico de execuções da
página Executar, marcadas como agendadas, com um link para o agendamento.

Se um item da biblioteca executado por um agendamento não tiver implementação para nenhum dos destinos, a execução é registrada como falha; ela
nunca é ignorada em silêncio. Um item não pode ser excluído enquanto um agendamento o executa.

## Agendamentos pela API {#schedules-through-the-api}

Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/) e o Procy hospedado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Executar um item da biblioteca todo domingo às 02:30 em dois grupos:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/schedules" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Weekly OS updates",
    "schedule": "30 2 * * 0",
    "type": "library",
    "library_entry_id": "4943d682-7874-4f7a-999c-b4ff5493fc3f",
    "group_ids": ["linux-servers", "windows-servers"],
    "execute_concurrently": true,
    "abort_on_error": false
  }' | jq
```

Campos:

`name`, `schedule` (obrigatórios)
: O nome e a expressão cron.

`type` (obrigatório)
: `command`, `script`, `library` ou `backup`.

`command`, `script`, `library_entry_id`
: O que executar, de acordo com o tipo. `script` vai codificado em base64.

`backup_id`, `profile_backup_id`
: Para `backup`: um backup, ou o backup de um perfil de dispositivos em todos os dispositivos do perfil. Exatamente um
  dos dois. Um agendamento de backup não tem destinos. Cada execução é uma multitarefa com uma tarefa por dispositivo.

`client_ids`, `group_ids`, `tags`
: Os destinos, como nos [comandos em vários dispositivos](/docs/automation/command-execution/#several-devices).

`interpreter`, `cwd`, `is_sudo`, `timeout_sec`
: Só para `command` e `script`; um item da biblioteca traz os próprios.

`execute_concurrently`, `abort_on_error`
: Como nos comandos em vários dispositivos.

`overlaps`
: `true` permite que uma nova execução comece enquanto a anterior ainda está em andamento. Padrão `false`.

`GET /schedules` lista os agendamentos (com `filter[...]` e `sort`); `GET`, `PUT` e `DELETE /schedules/{id}` leem,
substituem e removem um agendamento. As execuções de um agendamento são multitarefas: `GET /commands?filter[schedule_id]=<id>&sort=-started_at`.

## Mover agendamentos para outro servidor {#moving-schedules-to-another-server}

**Só auto-hospedado.** Quando você move um servidor autônomo para o Postgres com `rportd import`, os agendamentos vão junto. Cada
tenant tem as próprias cópias dos itens integrados, com IDs próprios, então a importação aponta os agendamentos que executam um
item integrado (como **OS updates**) para a cópia do tenant; os seus próprios itens mantêm os IDs. Veja
[mover um servidor autônomo para o Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres).
