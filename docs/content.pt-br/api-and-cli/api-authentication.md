---
title: "Tokens de API e autenticação"
weight: 10
slug: api-authentication
source_hash: ffdff20db7812a546278c2d3f8ec3d505822c9557a163eaae58dd81c5587b085
---
{{< toc >}}

Scripts e integrações chamam a API do Procy com um **token de API** pessoal. Esta página mostra como criar um, como
chamar a API com ele e as outras formas de autenticação. Ela vale para o Procy hospedado e para servidores auto-hospedados.
Para saber onde um servidor auto-hospedado guarda os usuários, o login com dois fatores e a autenticação delegada, veja
[autenticação de usuários](/docs/self-hosting/user-authentication/).

## Criar um token de API {#create-an-api-token}

1. Na interface web, abra **Configurações → Tokens de API** e clique em **Adicionar token de API**.
2. Digite um **Nome**, como "script de backup".
3. Escolha um **Escopo**:

   | Escopo | Permite |
   | --- | --- |
   | **Leitura** | Só requisições `GET`, sem WebSockets. |
   | **Leitura + escrita** | Tudo o que você mesmo pode fazer. |
   | **Acessos de cliente (admin)** | Só os endpoints de credenciais de cliente (`/clients-auth`). Só para administradores. |

4. Opcionalmente, defina **Expira em**. Sem isso, o token vale até você excluí-lo.
5. Copie o token em **Token criado**. Ele é mostrado só uma vez.

O token tem esta cara: `Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a`. A parte antes do sublinhado é o
**prefixo** dele, que a lista de tokens mostra para você distinguir os tokens. **Editar** altera o nome e a validade de um token;
**Excluir** o revoga na hora.

Um token age como você, com as suas permissões, na organização em que você o criou. Se você pertence a várias
organizações, crie um token em cada uma em que quiser usar scripts. Ser removido de uma organização revoga os seus tokens
nela.

Os tokens de API continuam funcionando quando você entra com Google, Microsoft ou outro provedor de identidade, quando a sua organização exige
esse login e quando você usa login com dois fatores: eles não são senhas.

## Chamar a API {#call-the-api}

Envie o seu nome de usuário e o token com autenticação HTTP básica. No Procy hospedado, o seu nome de usuário é o endereço de e-mail
com que você entra, e a API fica em `https://procy.sh/api/v1`:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a'

curl -s -u "$CREDS" "$PROCY/me" | jq
curl -s -u "$CREDS" "$PROCY/clients" | jq '.data[] | {id, name, connection_state}'
```

Em um servidor auto-hospedado, use o endereço dele, por exemplo `https://procy.example.com/api/v1`.

A API responde em JSON; o [jq](https://jqlang.github.io/jq/) deixa a resposta legível. Os resultados ficam em `data`; os erros vêm
como uma lista em `errors`, cada um com `code`, `title` e `detail`. Um token errado ou expirado retorna `401`. Uma requisição
que o escopo do token não permite é recusada com "the scope of the provided token is not authorized for this
operation". Depois de várias tentativas malsucedidas, o servidor responde `429` por um tempo, então um script deve parar no primeiro
`401` em vez de tentar de novo.

Veja os endpoints na [referência da API](/docs/api-and-cli/api-reference/) e, no
[procy-cli](/docs/api-and-cli/cli/), comandos prontos construídos sobre eles.

{{< hint type=important >}}
Trate um token como uma senha: mantenha-o fora de scripts sob controle de versão (leia-o de uma variável de ambiente ou de um
cofre de segredos), dê a ele o menor escopo que funcione e defina uma validade para tokens que você entrega a outros sistemas.
{{< /hint >}}

## Gerenciar tokens pela API {#manage-tokens-through-the-api}

| Método e caminho | O que faz |
| --- | --- |
| `GET /me/tokens` | Lista os seus tokens (prefixo, nome, escopo, criação, validade; nunca o segredo). |
| `POST /me/tokens` | Cria um token: `{"name": "...", "scope": "read", "expires_at": "2027-01-01T00:00:00Z"}`. A resposta contém o token, uma única vez. |
| `PUT /me/tokens/{prefix}` | Altera `name` e `expires_at`. |
| `DELETE /me/tokens/{prefix}` | Revoga o token. |

## Contas de serviço {#service-accounts}

Um script ou um job de CI não deve usar o token de uma pessoa: ele para de funcionar quando essa pessoa sai, e em uma organização
que exige SSO o job não tem uma conta Google ou Microsoft para entrar. Use uma **conta de serviço**
(servidores com `[storage] backend = "postgres"`, como o Procy hospedado):

* Ela é um membro cuja forma de entrar é **service**. Ela nunca entra: sem senha, sem SSO, sem sessões. O
  login dela pode ser qualquer nome, como `ci-rollout`; não precisa ser um endereço de e-mail.
* Os grupos dela decidem o que ela pode fazer, como para qualquer outra pessoa. Dê a ela o menor conjunto que funcione.
* Um administrador cria e revoga os tokens de API dela; o job envia um deles com autenticação básica como
  `<login>:<token>`. As alterações de tokens ficam no log de auditoria da organização.

Na página **Usuários**, escolha **Adicionar conta de serviço** e depois **Tokens de API** na linha dela. Pela API:

```shell
# cria a conta de serviço (sessão ou token de um administrador)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "ci-rollout", "sign_in": "service", "groups": ["ci-rollout"]}' \
  https://procy.example.com/api/v1/users
# dá um token a ela (a resposta o contém, uma única vez)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name": "ci 2026-12", "scope": "read+write", "expires_at": "2027-12-01T00:00:00Z"}' \
  https://procy.example.com/api/v1/users/ci-rollout/tokens | jq -r .data.token
```

| Método e caminho (administradores) | O que faz |
| --- | --- |
| `GET /users/{login}/tokens` | Lista os tokens da conta de serviço. |
| `POST /users/{login}/tokens` | Cria um (como `POST /me/tokens`). |
| `PUT /users/{login}/tokens/{prefix}` | Altera `name` e `expires_at` dele. |
| `DELETE /users/{login}/tokens/{prefix}` | Revoga o token. |

Essas rotas respondem `409` para quem não é conta de serviço: as pessoas gerenciam os próprios tokens.

Um membro existente vira conta de serviço com `PUT /users/{login}` `{"sign_in": "service"}` (ou **Editar** na
página Usuários): as sessões dele terminam na hora, a senha para de funcionar, e os tokens que ele já tem continuam funcionando. Um login
que também pertence a outras organizações não pode virar conta de serviço, e ninguém pode transformar a si mesmo em uma.

**Trocar um token:** crie o token novo, passe o job para ele e depois revogue o antigo. Uma requisição com um token
revogado conta como login malsucedido, e depois de várias o servidor responde `429` para o login inteiro por um tempo, o que
bloquearia também o token novo.

## Tokens de sessão {#session-tokens}

A interface web usa tokens de sessão de curta duração (JWTs). Você também pode obter um para um script, entrando em
`/login` com a sua **senha** e enviando o token como bearer token:

```shell
TOKEN=$(curl -s -u admin:$PASSWORD "https://procy.example.com/api/v1/login?token-lifetime=3600" | jq -r .data.token)
curl -s -H "Authorization: Bearer $TOKEN" https://procy.example.com/api/v1/clients | jq
```

`token-lifetime` é em segundos: 10 minutos por padrão, no máximo 90 dias. `DELETE /logout` encerra a sessão.

Isso precisa de uma senha, então serve principalmente para servidores auto-hospedados. No Procy hospedado, você entra com Google ou Microsoft e
não tem senha; use um token de API.

Com o login com dois fatores ativado, `/login` retorna um token que só serve para `/verify-2fa`. Envie o código para lá com
esse token para obter um token de sessão completo; veja
[autenticação de dois fatores](/docs/self-hosting/user-authentication/#two-factor-auth).

### Tokens de sessão para uma CLI, sem senha {#session-tokens-for-a-cli-without-a-password}

Uma ferramenta de linha de comando pode obter um token de sessão do jeito que uma TV faz login (uma autorização de dispositivo, como na RFC 8628), com
Google, Microsoft ou uma senha, e o login com dois fatores feito no navegador:

1. `POST /cli-login` (sem autenticação, `{"client_name": "laptop"}` opcional) retorna um `device_code`, um `user_code`
   curto como `ABCD-EFGH`, uma `verification_uri` (a página `/cli-login` da interface web), `expires_in`
   (600 segundos) e `interval` (5 segundos).
2. Você abre a página, com login na organização que a ferramenta vai usar, confere o código e o aprova. A página
   avisa quando o login foi iniciado de uma rede diferente da sua (`same_ip`): aprove só códigos que a sua própria ferramenta
   mostra.
3. A ferramenta consulta `POST /cli-login/token` com `{"device_code": "..."}` a cada `interval` segundos. Até você aprovar,
   ela recebe um erro 400 com o código `authorization_pending` (ou `slow_down`, `expired_token`, `access_denied`);
   depois, uma única vez, `{"token", "username", "organization", "expires_at"}`. Adicione `"token_lifetime"` em segundos para escolher
   a duração da sessão: 30 dias por padrão, no máximo 90 dias.

A sessão é do login que a aprovou, na organização da sessão que aprovou, e com o mesmo tipo de login
(o mesmo provedor, ou uma senha), então a política de login da organização se aplica. Ela pode trocar de organização com
`POST /me/organization`, aparece junto com as suas outras sessões, e `DELETE /logout` a encerra. O endereço da página vem
de `[oidc] ui_url`, senão de `[signup] public_url`, senão de `[api] base_url`, senão do endereço que a ferramenta chamou.

## Autenticação básica com senha {#basic-authentication-with-a-password}

Um servidor auto-hospedado também aceita o seu nome de usuário e a sua senha em cada requisição, do mesmo jeito que um token:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients | jq
```

Isso deixa de funcionar quando o login com dois fatores está ativado, quando a sua organização exige login por um provedor de
identidade e para logins que pertencem a mais de uma organização. Use um token de API nesses casos (e, de preferência,
sempre), para que o script não guarde a sua senha.

**Auto-hospedado:** os tokens de sessão são assinados com `[api] jwt_secret`. Se você não o definir, um segredo aleatório é criado
na primeira inicialização e salvo como `rportd-jwt-secret.txt` no diretório de dados. Servidores que precisam aceitar os tokens uns dos outros
precisam do mesmo segredo (pelo menos 16 caracteres, por exemplo `openssl rand -hex 32`).
