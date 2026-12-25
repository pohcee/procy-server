---
title: "Grupos de dispositivos"
weight: 30
slug: client-groups
source_hash: 9a8e4d1e7db9a1b8094e2ae2ace91dacba14b11018dd0bcca61470483d13c0fa
---
{{< toc >}}

Um grupo de dispositivos é um conjunto nomeado de dispositivos. A API e a configuração o chamam de **client group** (`/client-groups`).
Use grupos para [dar acesso a grupos de usuários](/docs/devices/who-can-reach-a-device/) a muitos dispositivos de uma vez, para executar comandos
e agendamentos em muitos dispositivos e para filtrar a lista de dispositivos. Um grupo pode listar dispositivos escolhidos ou selecioná-los por regras,
como todos os dispositivos Linux com uma tag. Os dispositivos que atendem às regras entram no grupo sozinhos. Esta página vale para o
Procy hospedado e para servidores auto-hospedados.

## Gerenciar grupos {#manage-groups}

Os administradores veem os grupos em **Configurações → Grupos de dispositivos**, com quantos dispositivos cada um tem, quantos deles
estão online, as regras dele por extenso e os **Grupos de usuários permitidos**. Um grupo sem grupos de usuários permitidos mostra
**Somente administradores**: ninguém mais acessa os dispositivos dele por meio do grupo. Na página **Dispositivos**, o seletor de grupos filtra
a lista por grupo.

**Adicionar grupo** abre o editor. Dê ao grupo um ID e uma descrição e escolha os dispositivos dele:

- **Dispositivos escolhidos**: escolha dispositivos de uma lista. O grupo tem exatamente esses dispositivos, e você pode adicionar ou remover um de cada
  vez, também a partir do cartão **Acesso** do dispositivo (**Adicionar ao grupo**).
- **Dispositivos com tags**: todos os dispositivos com uma tag, por exemplo `ci`.
- **Regras personalizadas**: uma linha por regra, como família do SO, nome ou um rótulo, com "Dispositivos que atendem a **todas** estas regras".
  Os valores são chips; `*` é um curinga. Uma regra de tag pode exigir **qualquer uma** ou **todas** as tags dela.

Enquanto você edita, a **prévia** lista os dispositivos que corresponderiam, com os valores de regra que corresponderam em cada um. Quando uma
alteração tiraria dispositivos do grupo, a prévia os lista. Salvar um grupo que não corresponde a nenhum dispositivo pede
confirmação.

Em **Grupos de usuários permitidos**, escolha entre os seus grupos de usuários existentes. Os membros deles acessam todos os dispositivos do grupo. Você
também pode definir isso a partir do grupo de usuários: veja [Quem pode acessar um dispositivo](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Alterar as regras de um grupo no editor envia as novas regras. Alterar só a descrição ou os grupos de usuários permitidos mantém
as regras como estão.

## Regras {#rules}

Os `params` de um grupo decidem quais dispositivos pertencem a ele. Cada parâmetro recebe uma lista de valores:

- um valor exato, sem diferenciar maiúsculas de minúsculas: `"client_id": ["web-01", "web-02"]` seleciona esses dois dispositivos;
- um valor com curingas `*`, sem diferenciar maiúsculas de minúsculas: `"os_family": ["linux*", "*win*"]` seleciona dispositivos cuja família de SO começa
  com `linux` ou contém `win`.

Um dispositivo atende a um parâmetro se atender a qualquer um dos valores dele. Com vários parâmetros, um dispositivo precisa atender a todos
eles:

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

seleciona dispositivos que têm a tag `QA` ou uma tag que começa com `my-tag`, **e** cuja família de SO começa com `linux`
ou `ubuntu`. Para um parâmetro com vários valores no dispositivo, como tags ou endereços IP, basta um valor que corresponda.

Para exigir várias tags ao mesmo tempo, use `and`:

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` funciona do mesmo jeito e é o padrão para uma lista simples.

Uma regra de rótulo lista chaves de rótulo e os valores que cada uma pode ter:

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

seleciona dispositivos com um rótulo `site` que começa com `lab-` **e** um rótulo `role` igual a `web` ou `db`. Toda chave listada precisa
estar no dispositivo.

Três coisas para ter em mente:

- Um grupo **sem regras** (`"params": {}`) não corresponde a nenhum dispositivo.
- Uma regra omitida não limita o grupo, então **remover uma regra amplia o grupo**. Uma regra com lista vazia
  (`"client_id": []`) não corresponde a nenhum dispositivo.
- Tags e rótulos são [mantidos pelo Procy](/docs/devices/attributes/) e não podem ser alterados a partir do dispositivo. Nome, nome do host,
  SO, endereços e versão vêm do dispositivo a cada conexão.

Os parâmetros são `client_id`, `name`, `hostname`, `os`, `os_arch`, `os_family`, `os_kernel`, `ipv4`, `ipv6`,
`tag`, `label`, `version` (versão do cliente), `address`, `client_auth_id` (a
[credencial de dispositivo](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access) com que o dispositivo se conecta)
e `connection_state`.

O `client_ids` de um grupo lista os dispositivos que pertencem a ele. É somente leitura.

## Gerenciar grupos pela API {#manage-groups-through-the-api}

Os endpoints `/client-groups` criam, alteram, listam e excluem grupos de dispositivos. Alterar um grupo exige um administrador.
Troque `https://procy.sh` pelo endereço do seu próprio servidor se você usa auto-hospedagem, e veja
[Autenticação da API](/docs/api-and-cli/api-authentication/) para os tokens.

### Criar um grupo {#create-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Alterar um grupo {#change-a-group}

Uma alteração substitui a descrição e os grupos de usuários permitidos. Omita `params` para manter as regras do grupo como
estão, ou envie `"params": {}` para removê-las. Esta alteração define as três coisas:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Mostrar um grupo {#show-a-group}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

A resposta lista todos os parâmetros; os que não estão definidos vêm como `null` (omitidos acima). `GET /api/v1/client-groups` lista
todos os grupos.

### Prévia das regras de um grupo {#preview-a-groups-rules}

`POST /api/v1/client-groups/preview` retorna os dispositivos a que as regras corresponderiam, sem salvar nada. Adicione
`group_id` quando estiver editando um grupo, para ver também os dispositivos que sairiam dele:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` lista no máximo 200 dispositivos, ordenados por nome; `total` conta todos. Regras que o salvamento recusaria retornam 400
com a mesma mensagem.

### Adicionar ou remover um dispositivo {#add-or-remove-one-device}

Em um grupo de dispositivos escolhidos (a única regra dele é `client_id`, ou ele não tem regras), adicione ou remova um dispositivo sem
enviar o grupo inteiro:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

Um grupo que seleciona dispositivos por outras regras responde 409 (`group_has_rules`). Remover o último dispositivo deixa
`"client_id": []`, que não corresponde a nenhum dispositivo.

### Excluir um grupo {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

Os dispositivos em si não são afetados.
