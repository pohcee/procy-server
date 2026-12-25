---
title: "Autenticação de usuários e 2FA"
weight: 25
slug: user-authentication
source_hash: b621a46097ccca8dd36c3ff08282d7305534dcab42b0059f709c8508fb1d3cf2
---
{{< toc >}}

**Somente auto-hospedado.** Esta página trata de onde um `rportd` auto-hospedado guarda os seus usuários e senhas, do login de dois fatores e de como delegar a autenticação a um proxy reverso. No Procy hospedado, as pessoas entram com Google ou Microsoft, e os membros são gerenciados em [organizações](/docs/hosted/organizations/). Para tokens de API e chamadas à API, veja [tokens de API e autenticação](/docs/api-and-cli/api-authentication/).

{{< hint type=tip >}}
Sempre que possível, deixe as pessoas entrarem pelo seu provedor de identidade com [OIDC](/docs/self-hosting/oidc/) em vez de manter senhas no servidor. Os scripts usam então [tokens de API](/docs/api-and-cli/api-authentication/).
{{< /hint >}}

## Armazenar credenciais, gerenciar usuários {#storing-credentials-managing-users}

O `rportd` lê os seus usuários de um destes três lugares:

1. um único usuário com uma senha em texto puro no `rportd.conf`,
2. um arquivo de usuários com senhas em hash bcrypt,
3. tabelas de banco de dados com senhas em hash bcrypt.

Use exatamente um; o `rportd` se recusa a iniciar com mais de um. Para gerenciar os usuários na interface web ou pela API, armazene-os em um banco de dados. Um servidor com [Postgres](/docs/self-hosting/postgres/) guarda os usuários no Postgres e não precisa de nenhuma das opções abaixo.

{{< hint type=important title="As permissões exigem um banco de dados" >}}
Somente um banco de dados com uma tabela `group_details` (`auth_group_details_table`) consegue armazenar as [permissões dos grupos de usuários](/docs/hosted/permissions-model/). Com um único usuário ou um arquivo de usuários, as permissões não podem ser avaliadas, então somente os membros de `Administrators` podem executar comandos e scripts, criar túneis ou usar o cofre, o agendador e os envios; todos os outros usuários recebem "403 Forbidden". O `rportd` registra um aviso sobre isso na inicialização.
{{< /hint >}}

### Usuário único fixo na configuração {#hardcoded-single-user}

Na seção `[api]` do `rportd.conf`:

```toml
[api]
  auth = "admin:<your-password>"
```

O `rportd` se recusa a iniciar com as credenciais de exemplo do `rportd.example.conf`. O login de dois fatores não está disponível com um único usuário.

### Arquivo de usuários {#user-file}

Para vários usuários, crie um arquivo JSON com senhas em hash bcrypt:

{{< tabs "user-file" >}}
{{< tab "2FA desativado" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"]
  },
  {
    "username": "bunny",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Bunnies"]
  }
]
```

{{< /tab >}}
{{< tab "2FA por e-mail ou Pushover" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "two_fa_send_to": "admin@example.com"
  }
]
```

{{< /tab >}}
{{< tab "Aplicativo autenticador (TOTP)" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "totp_secret": ""
  }
]
```

`totp_secret` é preenchido quando o usuário cria um segredo com `/me/totp-secret`.

{{< /tab >}}
{{< /tabs >}}

Aponte o `rportd` para ele, por exemplo `/var/lib/rport/api-auth.json`, e verifique se nenhuma outra opção de autenticação está definida:

```toml
[api]
  auth_file = "/var/lib/rport/api-auth.json"
```

O arquivo é lido na inicialização e ao recarregar (`kill -SIGUSR1 <pid>`); as alterações feitas enquanto o `rportd` roda não têm efeito até lá. Crie hashes bcrypt com o `htpasswd` dos utilitários do Apache e copie a parte depois dos dois-pontos:

```shell
htpasswd -nbB admin 'Super-Secret$Passw0rD'
admin:$2y$05$Wgzg0fwtiCNYfP69k2uYKuYbmmFtd5RPK7W7mkgemuGkfXB2kgcdW
```

### Banco de dados {#database}

Para guardar os usuários em um banco de dados (por exemplo, para compartilhá-los com outro software), configure a conexão global com o banco de dados na seção `[database]` do `rportd.conf` (MySQL/MariaDB ou SQLite; veja o `rportd.example.conf`) e depois indique as tabelas em `[api]`:

```toml
[api]
  #auth = ... e auth_file = ... não podem estar definidos
  auth_user_table = "users"
  auth_group_table = "groups"
  auth_group_details_table = "group_details"
```

Crie as tabelas. As senhas são armazenadas em hash bcrypt; `two_fa_send_to` e `totp_secret` são necessários para o login de dois fatores.

{{< tabs "db-tables" >}}
{{< tab "MySQL/MariaDB" >}}

```toml
[database]
  db_type = "mysql"
  db_host = "localhost:3306"
  #db_host = "socket:/var/run/mysqld/mysqld.sock"
  db_user = "rport"
  db_password = "<password>"
  db_name = "rport"
```

```sql
CREATE TABLE `users` (
  `username` varchar(150) NOT NULL,
  `password` varchar(255) NOT NULL,
  `password_expired` bool NOT NULL default false,
  `two_fa_send_to` varchar(150),
  `token` varchar(128) default NULL,
  `totp_secret` longtext,
  UNIQUE KEY `username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `groups` (
  `username` varchar(150) NOT NULL,
  `group` varchar(150) NOT NULL,
  UNIQUE KEY `username_group` (`username`,`group`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `group_details` (
  `name` varchar(150) NOT NULL,
  `permissions` longtext DEFAULT '{}',
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```toml
[database]
  db_type = "sqlite"
  db_name = "/var/lib/rport/database.sqlite3"
```

Crie o arquivo, pertencente ao usuário `rport`, e as tabelas:

```shell
sudo -u rport sqlite3 /var/lib/rport/database.sqlite3
```

```sql
CREATE TABLE "users" (
  "username" TEXT(150) NOT NULL,
  "password" TEXT(255) NOT NULL,
  "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0,
  "token" TEXT(36) DEFAULT NULL,
  "two_fa_send_to" TEXT(150),
  "totp_secret" TEXT
);
CREATE UNIQUE INDEX "main"."username" ON "users" ("username" ASC);
CREATE TABLE "groups" (
  "username" TEXT(150) NOT NULL,
  "group" TEXT(150) NOT NULL
);
CREATE UNIQUE INDEX "main"."username_group" ON "groups" ("username" ASC, "group" ASC);
CREATE TABLE "group_details" (
  "name" TEXT(150) NOT NULL,
  "permissions" TEXT DEFAULT "{}"
);
CREATE UNIQUE INDEX "main"."group_details_name" ON "group_details" ("name" ASC);
```

{{< /tab >}}
{{< /tabs >}}

Reinicie o `rportd` e depois adicione o primeiro administrador. Gere o hash de uma senha forte com `htpasswd -nbB admin '<password>'` e insira-o:

```sql
INSERT INTO users (username, password) VALUES ('admin', '<bcrypt hash>');
INSERT INTO groups VALUES ('admin', 'Administrators');
```

Com o login de dois fatores por e-mail ou Pushover, defina também o `two_fa_send_to` do usuário.

### Gerenciar usuários {#manage-users}

Com os usuários em um banco de dados, os administradores os gerenciam na interface web (**Configurações → Usuários** e **Grupos de usuários**) ou pela API:

```shell
# listar
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/users | jq
# adicionar
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{"username": "willy", "password": "<NEW_PASSWORD>", "groups": ["Administrators"]}'
# alterar uma senha
curl -s -u admin:$PASSWORD -X PUT https://procy.example.com/api/v1/users/willy \
  -H 'Content-Type: application/json' \
  --data-raw '{"password": "<NEW_PASSWORD>"}'
```

As novas senhas precisam ter pelo menos 14 caracteres (`password_min_length`) e passar em uma verificação contra palavras e padrões comuns (`password_zxcvbn_minscore`).

### Gerenciar usuários pela linha de comando {#manage-users-from-the-command-line}

O `rportd user` adiciona, altera e exclui usuários diretamente no arquivo de usuários ou no banco de dados configurado, o que você estiver usando. Execute-o com o usuário com o qual o `rportd` roda (normalmente `rport`), não como root, para que as permissões dos arquivos continuem certas:

```shell
sudo -u rport rportd user change -u <USERNAME> -p -c /etc/rport/rportd.conf
```

`rportd user help` lista os comandos (`add`, `change`, `delete`) e as opções deles.

## Autenticação de dois fatores {#two-factor-auth}

O login de dois fatores confirma cada login com um código, que é **enviado** ao usuário (e-mail, Pushover, o seu próprio script ou URL) ou gerado por um **aplicativo autenticador** (TOTP). Use um ou outro, não os dois. O login de dois fatores exige um arquivo de usuários ou um banco de dados (não um único usuário no `rportd.conf`). Depois de ativado, a autenticação básica com senha deixa de funcionar em todos os endpoints, exceto `/login`; os scripts usam [tokens de API](/docs/api-and-cli/api-authentication/).

### Códigos enviados ao usuário {#codes-sent-to-the-user}

1. Escolha a forma de entrega em `[api]`:

   ```toml
   [api]
     two_fa_token_delivery = 'smtp'   # ou 'pushover', uma URL, ou o caminho de um script
     two_fa_token_ttl_seconds = 600
   ```

2. Configure a entrega: [SMTP](/docs/self-hosting/2fa-messaging/#smtp), [Pushover](/docs/self-hosting/2fa-messaging/#pushover), ou um script ou URL, como descrito em [mensagens de 2FA](/docs/self-hosting/2fa-messaging/).
3. Dê a cada usuário um `two_fa_send_to` (um endereço de e-mail ou uma chave de usuário do Pushover). Com um script ou URL, `two_fa_send_to_type` define como as alterações nele são verificadas: `'email'`, ou `'regex'` com `two_fa_send_to_regex`.
4. Reinicie o `rportd`.

O login passa então a ter duas etapas. `/login` envia o código e retorna um token de login que só serve para `/verify-2fa`:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/login | jq
```

```json
{
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "two_fa": {"send_to": "admin@example.com", "delivery_method": "email"}
  }
}
```

Envie o código com esse token para obter um token de sessão completo:

```shell
curl -s https://procy.example.com/api/v1/verify-2fa -X POST \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $LOGIN_TOKEN" \
  --data-raw '{"username": "admin", "token": "05Nfqm"}' | jq
```

Um código funciona uma única vez, e somente com o token de login para o qual foi enviado.

### Aplicativo autenticador (TOTP) {#authenticator-app-totp}

1. Defina `totp_enabled = true` em `[api]` (e deixe `two_fa_token_delivery` sem valor). Os usuários precisam de um campo `totp_secret` no arquivo de usuários ou no banco de dados.
2. Reinicie o `rportd`.

No primeiro login, `/login` responde com `"delivery_method": "totp_authenticator_app"` e `"totp_key_status": "pending"`. Na interface web, os usuários configuram o aplicativo em **Configurações → Perfil**, que mostra um QR code para escanear. Pela API, crie o segredo com o token de login:

```shell
curl -s -X POST -H "Authorization: Bearer $LOGIN_TOKEN" https://procy.example.com/api/v1/me/totp-secret
```

A resposta contém o `secret` e um código `qr` (um PNG em base64). Adicione-o ao aplicativo autenticador e depois envie o código atual do aplicativo para `/verify-2fa`, como acima. Um segredo só pode ser criado uma vez; guarde-o em segurança.

Configurações em `[api]`:

* `totp_login_session_ttl` (padrão `600s`): por quanto tempo depois do `/login` um código é aceito.
* `totp_account_name`: o nome da conta mostrado no aplicativo autenticador; dê a cada servidor o seu próprio.

Se um usuário perder o segredo:

* outro administrador pode excluí-lo: `DELETE /api/v1/users/{username}/totp-secret`,
* o próprio usuário pode excluir o seu com um token de sessão completo: `DELETE /api/v1/me/totp-secret`,
* ou limpe o `totp_secret` do usuário no arquivo de usuários ou no banco de dados.

O usuário cria então um novo segredo no próximo login.

## Autenticação delegada {#delegated-authentication}

Você pode deixar um proxy reverso autenticar os usuários, por exemplo com o Keycloak, um módulo de autenticação do Apache ou um portal de autenticação do Caddy. Se o proxy enviar um cabeçalho configurado, o `rportd` trata a requisição como autenticada e obtém o nome de usuário de um cabeçalho. Ele só aceita esses cabeçalhos dos proxies listados em `trusted_proxies`, e se recusa a iniciar com `auth_header` mas sem `trusted_proxies`; caso contrário, qualquer pessoa que alcançasse o `rportd` diretamente poderia entrar como qualquer outra. A autenticação delegada não é suportada no Postgres; use [OIDC](/docs/self-hosting/oidc/) nesse caso.

```toml
[api]
  ## A requisição conta como autenticada se este cabeçalho estiver presente.
  auth_header = "Authentication-IsAuthenticated"
  ## O cabeçalho que contém o nome de usuário (pode ser o mesmo cabeçalho).
  user_header = "Authentication-User"
  ## A autenticação por cabeçalho só é aceita destes proxies. Obrigatório.
  trusted_proxies = ["127.0.0.1/32"]
  ## Criar os usuários que ainda não existem, neste grupo.
  create_missing_users = true
  default_user_group = "Users"
```

Os clientes continuam chamando `/api/v1/login` para obter um token de sessão e o enviam em todas as requisições. Para entrar diretamente na interface web, envie os usuários para `https://<SERVER>/auth/?auto-login=1&remember-me=24h`.

O proxy precisa exigir a sua própria autenticação somente em `/api/v1/login`. Se ele exigir autenticação básica em todos os caminhos, a interface web deixa de funcionar, porque as requisições em segundo plano dela levam um token bearer no lugar.

Exemplo com o Caddy, que verifica uma senha em `/api/v1/login` e repassa um nome de usuário fixo:

```text
https://procy.example.com {
  reverse_proxy * 127.0.0.1:3000 {
    header_up Authentication-IsAuthenticated 1
    header_up Authentication-User jopapa
  }
  basicauth /api/v1/login {
    jomama <hash from caddy hash-password>
  }
}
```

Aqui você entra como `jomama` com a senha do proxy, e o Procy trata você como `jopapa`. Na prática, o proxy definiria o usuário a partir da sessão do seu provedor de identidade.
