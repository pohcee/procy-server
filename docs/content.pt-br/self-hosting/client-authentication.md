---
title: 'Autenticação de clientes'
weight: 50
slug: client-authentication
source_hash: 92ca97f96e69a5532e7bb4cec7e392172ae799c14ab265c818c6329442672eaf
---

{{< toc >}}

Escolha onde um servidor auto-hospedado guarda as credenciais com as quais os clientes fazem login: um client auth id e uma senha. No [procy.sh](https://procy.sh), e em qualquer servidor com [Postgres](/docs/self-hosting/postgres/), as credenciais ficam no banco de dados, e você as gerencia na página **Credenciais de dispositivo** da interface web ou pela API; você pode pular esta página.

Um servidor independente lê as credenciais dos clientes de uma destas três origens:

1. uma única credencial no arquivo de configuração;
2. um arquivo JSON;
3. uma tabela de banco de dados.

Use somente uma; não é possível misturá-las. Com um arquivo ou uma tabela, você pode gerenciar as credenciais pela API e pela interface.

## Uma única credencial {#a-single-credential}

{{< hint type=caution >}}
Não use em produção. Se todos os clientes compartilharem uma credencial, você não consegue bloquear um único cliente, e se a senha vazar você precisa reconfigurar todos os clientes.
{{< /hint >}}

Na seção `[server]` do `rportd.conf`:

```text
auth = "rport:a-strong-password12345"
```

O `rportd` se recusa a iniciar com a credencial de exemplo `clientAuth1:1234` do `rportd.example.conf`. Reinicie o `rportd` para aplicar a alteração.

Um cliente passa a credencial de uma destas três formas; vale a primeira encontrada:

1. a linha de comando: `--auth rport:a-strong-password12345`;
2. o arquivo de configuração dele, na seção `[client]`: `auth = "rport:a-strong-password12345"`;
3. a variável de ambiente `RPORT_AUTH`.

## Um arquivo {#a-file}

Para ter uma credencial por cliente, crie um arquivo JSON, por exemplo `/var/lib/rport/client-auth.json`:

```json
{
    "client1": "yienei5Ch-quoo3Eiv",
    "client2": "ieRi1Noo2-Thaech4u",
    "client3": "Oow8ooqu-ahGh2iet"
}
```

e aponte para ele na seção `[server]`:

```text
auth_file = "/var/lib/rport/client-auth.json"
```

O `rportd` só lê o arquivo na inicialização; as edições feitas enquanto ele roda não têm efeito até um reinício. Para gerenciar as credenciais pela API e pela interface, torne o arquivo gravável pelo usuário `rport` (`chown rport /var/lib/rport/client-auth.json`).

## Usar uma tabela de banco de dados {#using-a-database-table}

Configure primeiro a conexão com o banco de dados na seção `[database]` do `rportd.conf`. MySQL/MariaDB e SQLite são suportados; a [configuração de exemplo](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) explica as configurações. Crie a tabela você mesmo:

{{< tabs "create-table" >}}
{{< tab "MySQL/MariaDB" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
);
```

{{< /tab >}}
{{< /tabs >}}

Depois, indique a tabela na seção `[server]` e reinicie o `rportd`:

```text
auth_table = "clients_auth"
```

## No Postgres {#on-postgres}

Em um servidor com `[storage] backend = "postgres"`, as configurações `auth`, `auth_file` e `auth_table` são recusadas: as credenciais ficam armazenadas no Postgres, como hashes argon2id. Quando você cria uma, a senha é mostrada uma única vez (deixe-a vazia e o servidor gera uma); depois disso, ninguém consegue lê-la, nem mesmo um administrador. Os client auth ids são únicos entre todas as organizações do servidor, porque o id diz ao servidor a qual organização um cliente pertence. [Migrar para o Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres) mantém os ids e as senhas existentes, então os clientes continuam funcionando sem alterações.

## Gerenciar credenciais pela API {#manage-credentials-through-the-api}

O endpoint `/clients-auth` da [API](/docs/api/) lista, adiciona e exclui credenciais e define novas senhas (somente administradores). Ele não está disponível com uma única credencial.

Liste as credenciais (servidores independentes mostram as senhas, servidores Postgres não):

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients-auth | jq
```

Adicione uma:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth \
  -u admin:$PASSWORD \
  -H 'Content-Type: application/json' \
  --data-raw '{"id": "client4", "password": "<CLIENT_PASSWORD>"}'
```

Os ids e as senhas precisam ter pelo menos 3 caracteres. A API suporta filtros e paginação.

Dê uma nova senha a uma credencial existente (um corpo vazio, ou `{}`, faz o servidor gerar uma; ou envie `{"password": "<NEW_PASSWORD>"}`). A resposta traz a nova senha, uma única vez:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth/client4/password \
  -u admin:$PASSWORD
```

```json
{"data": {"id": "client4", "password": "<NEW_PASSWORD>"}}
```

A nova senha substitui a antiga, e é assim que você consegue que uma senha seja mostrada de novo no Postgres, onde a antiga não pode ser lida. Um dispositivo conectado com a senha antiga continua conectado, mas o servidor recusa a senha antiga no próximo login do dispositivo (uma reconexão ou um reinício), então atualize a configuração `auth` do dispositivo ou reinstale o cliente com a nova senha. Um id desconhecido recebe HTTP 404. A alteração é registrada no log de auditoria, sem a senha.

Se uma ferramenta de terceiros gravar o arquivo ou a tabela diretamente, desative o acesso de escrita da API em `[server]`; as escritas recebem então HTTP 403:

```text
auth_write = false
```
