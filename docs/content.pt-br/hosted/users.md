---
title: "Usuários e grupos de usuários"
weight: 30
slug: users
source_hash: 1c3a08dd2de7f4a60f64e27118c1ef63b8c3f3ba49ad3af50b4199a3b084f286
---
{{< toc >}}

Usuários são as pessoas que entram no Procy. Esta página mostra como gerenciar usuários, os grupos e as sessões deles na
interface web e pela API. Ela vale para o Procy hospedado e para servidores auto-hospedados. No Procy hospedado, os usuários são
os membros da sua organização: para convidar pessoas e saber como elas entram, veja
[Organizações e membros](/docs/hosted/organizations/).

## Na interface web {#in-the-web-interface}

Os administradores gerenciam os usuários em **Configurações**:

- **Usuários** lista todos que podem entrar, com os grupos de cada um. No Procy hospedado, você adiciona pessoas com **Convidar membro**;
  em um servidor auto-hospedado com uma única organização, com **Adicionar usuário**. O menu de ações de cada usuário tem **Editar**,
  **Gerenciar sessões** (ver e encerrar os logins dele), **Formas de entrar** (as contas Google ou Microsoft vinculadas ao
  usuário, que você pode desvincular) e **Remover da organização** ou **Excluir**.
- **Grupos de usuários** lista os grupos, as permissões que cada um concede e quantos dispositivos cada um alcança. Um usuário recebe
  todas as permissões de todos os grupos de que participa. Veja o [modelo de permissões](/docs/hosted/permissions-model/). Abra um grupo
  para ver e alterar os **membros** e os **grupos de dispositivos** em que ele é permitido, e para ver os dispositivos que o têm na
  própria lista. Veja [Quem pode acessar um dispositivo](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Cada usuário gerencia a própria senha, a autenticação de dois fatores e a forma de entrar em **Configurações → Perfil**.

Remover ou excluir um usuário encerra as sessões dele e revoga os tokens de API dele na hora.

## Senhas {#passwords}

Onde os usuários têm senhas, o servidor gera um hash delas antes de armazená-las. Uma senha nova precisa ter pelo menos 14 caracteres
e passar por uma verificação contra palavras e padrões comuns. Em um servidor auto-hospedado, `password_min_length` e
`password_zxcvbn_minscore` na seção `[api]` alteram essas regras.

Contas que [entram somente com SSO](/docs/hosted/organizations/#require-single-sign-on) não precisam de senha.

## Pela API {#through-the-api}

Os endpoints `/users` e `/user-groups` gerenciam usuários e grupos. Eles exigem um administrador. A
[referência da API](/docs/api/) lista todos os campos. Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/);
troque `https://procy.sh` pelo endereço do seu próprio servidor se você usa auto-hospedagem.

### Listar usuários {#list-users}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/users
```

```json
{
  "data": [
    { "username": "admin@example.com", "groups": ["Administrators"] },
    { "username": "ops@example.com", "groups": ["Operators"] }
  ]
}
```

A lista nunca contém hashes de senha.

### Criar um usuário {#create-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "username": "ops@example.com",
    "password": "<NEW_PASSWORD>",
    "groups": ["Operators"]
  }'
```

No Procy hospedado, prefira **Convidar membro** na interface web: ele também resolve o caso de pessoas que já têm uma conta em
outra organização.

### Alterar um usuário {#change-a-user}

Envie só os campos que você quer alterar. `groups` substitui a lista inteira, então inclua todos os grupos em que o usuário deve
continuar:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/users/ops@example.com \
  -H 'Content-Type: application/json' \
  --data-raw '{ "groups": ["Operators", "Support"] }'
```

Mudanças de grupo valem na hora, inclusive para sessões já abertas. Uma troca de senha vale no
próximo login do usuário: uma sessão já aberta continua funcionando até terminar. Para encerrá-la agora, exclua as
sessões do usuário (`DELETE /api/v1/users/{user}/sessions`) ou use **Gerenciar sessões** na interface web.

### Excluir um usuário {#delete-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/users/ops@example.com
```

No Procy hospedado, isso remove o usuário só da sua organização.

### Definir as permissões de um grupo {#set-a-groups-permissions}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/Operators \
  -H 'Content-Type: application/json' \
  --data-raw '{ "permissions": { "commands": true, "tunnels": true, "monitoring": true } }'
```

### Definir os membros de um grupo {#set-a-groups-members}

Envie a lista inteira dos membros do grupo nesta organização. As pessoas que ficarem de fora saem do grupo:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/members \
  -H 'Content-Type: application/json' \
  --data-raw '{ "users": ["alice@example.com", "bob@example.com"] }'
```

Valem as mesmas regras de quando você altera os grupos de um usuário: uma organização mantém pelo menos um administrador, e onde os
usuários não podem ser alterados (um único usuário fixo), o servidor recusa.

### Definir os grupos de dispositivos em que um grupo é permitido {#set-the-device-groups-a-group-is-allowed-on}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{ "client_groups": ["ci-runners", "web-servers"] }'
```

Isso define exatamente quais [grupos de dispositivos](/docs/devices/client-groups/) permitem o grupo de usuários: ele é adicionado aos listados
e removido dos outros. `GET /api/v1/user-groups/support/access` mostra os membros, os grupos de dispositivos, os dispositivos
que o listam e quantos dispositivos ele alcança.

### Excluir um grupo {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/user-groups/support
```

Isso também remove o grupo de todos os grupos de dispositivos e da lista própria de cada dispositivo, e registra cada remoção no log
de auditoria. Um grupo criado depois com o mesmo nome começa sem nenhum acesso.

## Auto-hospedado: onde os usuários ficam armazenados {#self-hosted-where-users-are-stored}

Em um servidor auto-hospedado, os usuários ficam em um banco de dados, em um arquivo JSON ou em um único usuário fixo, como descrito em
[Autenticação da API](/docs/api-and-cli/api-authentication/). Isso muda o que você pode fazer:

- **Banco de dados:** tudo nesta página funciona. As permissões de grupo precisam da tabela `group_details`
  (`auth_group_details_table`).
- **Arquivo JSON (`auth_file`):** a API de usuários funciona, mas as alterações feitas fora da API só são lidas quando o `rportd`
  reinicia. As permissões de grupo não podem ser armazenadas, então só `Administrators` pode usar a maioria das funções.
- **Único usuário fixo (`auth`):** não há gerenciamento de usuários.

Crie pelo menos um usuário no grupo `Administrators` antes de usar a API de usuários.
