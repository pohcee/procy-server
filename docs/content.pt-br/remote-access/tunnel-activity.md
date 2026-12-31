---
title: "Atividade dos túneis"
weight: 60
slug: tunnel-activity
source_hash: a28cd848a9c943a9fa6ad485c114a73aeaa7ba0e3e85d589d59921babbbe9f87
---
{{< toc >}}

Um túnel até um dispositivo é uma porta pública no servidor, protegida apenas pela sua ACL (os endereços que têm permissão para usá-lo). A atividade dos túneis mostra quem usou os seus túneis: cada tentativa de conexão, de qual endereço, para qual dispositivo e túnel, se a ACL a deixou entrar, quanto tempo durou, quanto transportou e qual servidor a recebeu. Ela também mostra as conexões que as pessoas fazem com o próprio login pelo [`procy`](/docs/remote-access/connecting-with-procy/): quem as fez e se foram criptografadas até o dispositivo. Vale para o Procy hospedado e para servidores auto-hospedados.

## O que é registrado {#what-is-recorded}

O servidor que mantém um túnel registra cada tentativa de usá-lo:

* **Túneis TCP**: uma entrada por conexão.
* **Túneis UDP**: uma entrada por fluxo, ou seja, os datagramas de um endereço de origem. Um fluxo termina após 2 minutos sem datagramas.
* **Túneis pelo navegador** (RDP, VNC e HTTP pelo proxy de túneis): uma entrada por conexão com o proxy, com o endereço real do navegador.
* **Conexões pelo procy** (`procy forward`, `procy connect` e os comandos construídos sobre eles): uma entrada por conexão, com o protocolo `connect`, o nome de usuário da pessoa, sem porta pública e sem túnel.
* **Conexões por [túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/)** (beta): uma entrada por conexão, com o protocolo `door`. O dispositivo é o dispositivo de entrada, `tunnel_id` é o id do túnel, `remote` indica o destino e o dispositivo de saída, e `source_ip` é a máquina na rede do dispositivo de entrada. `encryption` `device` significa criptografado do dispositivo de entrada até o dispositivo de saída.
* **[Conexões diretas](/docs/devices/direct-connections/)** (beta) entre dispositivos e do `procy` são entradas como as outras, e a interface web mostra **Direto** no lugar do servidor. O servidor apresentou as duas pontas, mas não transportou os dados, e os bytes não contam como tráfego da sua organização. As conexões de páginas web até um programa em um dispositivo não são registradas aqui.
* **Tentativas negadas** são agrupadas: todas as tentativas de um endereço em um túnel dentro de um minuto formam uma única entrada, com o número de tentativas. Uma varredura de portas não consegue inundar o log.

Cada entrada tem:

| Campo | Significado |
| --- | --- |
| `id` | o id da entrada |
| `client_id`, `client_name` | o dispositivo (`client_name` fica vazio quando não é conhecido) |
| `tunnel_id`, `scheme`, `protocol` | o túnel, o seu serviço (ssh, rdp, ...) e `tcp`, `udp`, `proxy`, `connect` ou `door` |
| `local_port`, `remote` | a porta pública do túnel no servidor (0 para `connect` e `door`) e o destino dele do lado do dispositivo |
| `username` | quem o abriu por meio de um login (`procy`, um terminal no navegador, uma unidade); vazio para uma porta pública |
| `encryption` | `device`: criptografado até o dispositivo; `server`: legível no servidor; vazio para uma porta pública |
| `path` | `direct`: os dados foram [direto entre as duas pontas](/docs/devices/direct-connections/); vazio: pelo servidor |
| `node_id` | o servidor que a transportou (em um cluster) |
| `source_ip`, `source_port` | de onde veio a conexão (a porta é 0 para negações agrupadas) |
| `status`, `reason`, `attempts` | o resultado e, para uma negação ou falha, o motivo |
| `started_at`, `ended_at` | quando começou e terminou (`null` enquanto estiver aberta) |
| `bytes_to_device`, `bytes_to_user` | o que transportou em cada sentido; para conexões diretas, conforme informado pelas duas pontas |
| `state` | `active`, `closed` ou `lost` |
| `source_familiar` | se o endereço entrou na sua organização recentemente |

### Resultados {#outcomes}

* `allowed`: a ACL deixou a conexão entrar. Ela ainda pode estar aberta.
* `denied`: a ACL do túnel recusou o endereço. Para um túnel entre dispositivos, o endereço não é uma origem permitida, ou um limite foi atingido.
* `failed`: a conexão foi permitida, mas o servidor não conseguiu alcançar o destino do túnel por meio do dispositivo. Para um túnel entre dispositivos, veja [quando uma conexão falha](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).

### Estados {#states}

* `active`: a conexão está aberta, e o servidor que a mantém está em execução desde que ela começou.
* `closed`: a conexão terminou. Tentativas negadas e falhas estão sempre fechadas: elas não mantêm nada aberto.
* `lost`: o fim da conexão nunca foi informado, e o servidor que a mantinha reiniciou ou deixou de existir desde então. A conexão foi cortada nesse momento.

### Por que uma conexão terminou {#why-a-connection-ended}

Uma conexão que o próprio Procy encerrou, enquanto estava permitida e aberta, tem um `reason`:

* `public_ports`, mostrado como **Encerrada: as portas públicas foram restringidas**: um administrador restringiu as [portas públicas](/docs/hosted/organizations/#public-ports) da organização, e o túnel deixou de ser permitido. O túnel foi fechado com todas as suas conexões.
* `acl_changed`, mostrado como **Encerrada: não está mais na lista de IPs do túnel**: a lista de IPs do túnel foi alterada e não permite mais o endereço da conexão. As conexões de endereços que continuam na lista seguem abertas.

### Origens conhecidas {#familiar-sources}

Um endereço é **conhecido** quando alguém entrou na API ou na interface web da sua organização a partir dele nos últimos 30 dias. Uma conexão de um endereço desconhecido não é errada por si só (um administrador de dispositivos trabalhando de uma rede nova, por exemplo), mas merece uma olhada, principalmente quando o túnel não tem ACL. Servidores auto-hospedados sem Postgres não conseguem saber e informam `null`.

### Pessoa e criptografia {#person-and-encryption}

Uma conexão pelo `procy` até um dispositivo com um cliente Procy recente é criptografada do computador da pessoa até o dispositivo e tem `encryption` `device`. A interface web a mostra como **Criptografado até o dispositivo**. Uma conexão até um dispositivo com um cliente mais antigo, um terminal no navegador ou uma unidade tem `encryption` `server`, mostrado como **Legível no servidor**. Conexões com uma porta pública não têm nenhum dos dois campos preenchidos. Servidores anteriores a esta versão não enviam os dois campos; as entradas deles continuam como antes.

## Retenção {#retention}

As entradas são mantidas por 30 dias, como os eventos de conexão dos dispositivos, e depois excluídas.

## Privacidade {#privacy}

Somente endereços, portas, nomes de usuário, contagens e horários são registrados. Nada do que passa por um túnel é lido ou guardado.

## Na interface web {#in-the-web-interface}

Usuários com a permissão de **log de auditoria** encontram **Atividade dos túneis** no menu, em **Túneis**. Ela mostra as últimas 24 horas (conexões, tentativas negadas, falhas, conexões ativas agora e origens desconhecidas), as conexões por servidor e a lista de conexões, com filtros por dispositivo, túnel, resultado, estado, servidor, origem e pessoa. Uma conexão pelo `procy` mostra a pessoa no lugar da porta pública, e se foi criptografada até o dispositivo. Origens desconhecidas e negações ficam em destaque.

A página **Túneis** e a lista de túneis de cada dispositivo marcam os túneis sem ACL como **Aberto a qualquer endereço**. Dê uma ACL a esses túneis (veja [gerenciar túneis](/docs/remote-access/managing-tunnels/)), a menos que eles realmente precisem ser acessíveis de qualquer lugar.

## API {#api}

As duas rotas exigem a permissão de log de auditoria e retornam somente as conexões da sua organização. `GET /api/v1/status` informa `"tunnel_activity": true` em `capabilities` quando o servidor as oferece.

### Listar conexões {#list-connections}

`GET /api/v1/tunnel-activity`, das mais recentes para as mais antigas, aceita:

* `filter[client_id]`, `filter[tunnel_id]`, `filter[node_id]`, `filter[source_ip]`, `filter[username]`: correspondência exata;
* `filter[status]`: uma lista separada por vírgulas com `allowed`, `denied` e `failed`;
* `filter[state]`: `active`, `closed` ou `lost`;
* `filter[since]`, `filter[until]`: horários RFC 3339 (o início da conexão);
* `page[limit]` (padrão 50, no máximo 500) e `page[offset]`.

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### Resumo {#summary}

`GET /api/v1/tunnel-activity/summary?hours=24` (de 1 a 720, padrão 24) conta as conexões que começaram no período e as que estão ativas agora:

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` conta as entradas, e `denied_attempts`, as tentativas dentro delas. `unfamiliar_sources` conta os endereços de conexões permitidas que não eram conhecidos (`null` quando o servidor não consegue saber).

Parâmetros inválidos (um status ou estado desconhecido, um horário que não está em RFC 3339, um limite ou período fora do intervalo) recebem a resposta `400 Bad Request`.

## Verificações do operador {#operator-checks}

Os operadores de plataforma de um cluster encontram **Tunnel security** no console do operador. Ela lê a atividade de todas as organizações: totais, por organização e por servidor, e duas verificações de isolamento.

* **Origens entre organizações**: conexões permitidas com os túneis de uma organização a partir de um endereço que, no período, entrou em outras organizações (ou no console do operador) e nunca nessa organização. Isso pode ser inofensivo (um consultor que trabalha para várias organizações, uma rede de escritório compartilhada), mas é assim que apareceria uma organização usando o túnel de outra.
* **Túneis abertos**: túneis sem ACL em dispositivos que estão online. Qualquer pessoa na internet que descubra a porta pode tentar usá-los.

**Public-port use** lista, por organização, as portas públicas abertas para túneis: quantas vezes cada uma foi aberta e usada, e quando foi a última vez (`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`). As organizações não veem essa lista.

A visão geral do operador lista as duas verificações de isolamento quando elas não são zero. O detalhe de um servidor mostra as conexões recentes de túneis desse servidor, e o detalhe de uma organização, a atividade dos túneis dela.

A API do operador oferece o mesmo:

* `GET /api/v1/operator/tunnel-activity` aceita `org`, `node`, `client_id`, `status` (uma lista separada por vírgulas), `state`, `source_ip`, `username`, `limit` (padrão 50, no máximo 500) e `offset`. Cada entrada é como acima, com `org` e `org_name`.
* `GET /api/v1/operator/tunnel-activity/summary?days=7` (de 1 a 30): totais, organizações (com atividade ou túneis abertos), servidores, `cross_org_signals` e `open_tunnels`.
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30` (de 1 a 30): uma entrada por organização e endereço, com as conexões, o primeiro e o último horário delas, os túneis e dispositivos usados e as outras organizações (`other_orgs`; os operadores aparecem como "Operators").
* `GET /api/v1/operator/tunnel-activity/open-tunnels`: os túneis abertos com a organização, o dispositivo, o servidor, a porta pública e o destino de cada um.

Um endereço conta como de uma organização quando um dos membros dela usou a API a partir dele: uma sessão da API (mantida até expirar) ou um login bem-sucedido por senha ou OIDC no log de auditoria da organização. Os logins dos últimos 30 dias contam mesmo depois que a sessão deles acabou; tokens de API usados sem sessão não contam.

## Atualizar um cluster {#upgrading-a-cluster}

Os processos de dispositivos registram a sua atividade de túneis por meio da função de banco de dados `ingest_tunnel_connections`. Execute `rportd migrate --grant-to <application role> --grant-device-to <device role>` depois de instalar esta versão, como em toda versão, para que a role de dispositivos possa chamá-la. Um processo de dispositivos cuja role não tenha essa concessão ainda inicia: ele registra um aviso uma vez e guarda a atividade de túneis na sua caixa de saída até que a concessão seja dada.

Um processo de dispositivos de uma versão anterior se recusa a iniciar enquanto a role dele puder executar `ingest_tunnel_connections` (ele não permite nenhuma função SECURITY DEFINER que não conheça). Atualize os processos de dispositivos antes de fazer a concessão e, para reverter um deles, revogue-a primeiro: `REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`.

Para reverter um processo de dispositivos para antes desta versão, retire primeiro a concessão, porque um processo de dispositivos se recusa a iniciar quando a role dele pode executar uma função de banco de dados que ele não conhece:

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
