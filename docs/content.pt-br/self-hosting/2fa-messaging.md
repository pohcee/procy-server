---
title: "E-mail e mensagens de 2FA"
weight: 90
slug: 2fa-messaging
source_hash: 109dcda1e2965d7ce45d68d211f636b5dd278461961593a062820700ac308973
---
{{< toc >}}

Configure como um servidor auto-hospedado envia mensagens: e-mail por SMTP, notificações push pelo Pushover, ou o seu próprio script ou serviço web. No [procy.sh](https://procy.sh), isso já está feito para você.

O servidor envia mensagens para:

* a [autenticação de dois fatores](/docs/self-hosting/user-authentication/#two-factor-auth): o código de verificação enviado no login, pelo método escolhido com `two_fa_token_delivery` em `[api]`;
* no [Postgres](/docs/self-hosting/postgres/): links de cadastro e de confirmação de e-mail, [avisos de exclusão](/docs/self-hosting/multi-tenancy/#leaving) e [avisos de cobrança](/docs/self-hosting/payment-provider/), sempre por e-mail.

## SMTP {#smtp}

```text
[smtp]
  server = 'smtp.example.com:587'
  sender_email = 'procy@example.com'
  reply_to = 'support@example.com'
  auth_username = 'john.doe'
  auth_password = 'secret'
  secure = false
```

`server`
: O servidor SMTP e a porta, separados por dois-pontos. Obrigatório.

`sender_email`
: O endereço de remetente dos e-mails do servidor. Obrigatório.

`reply_to`
: Para onde vão as respostas aos e-mails, por exemplo de um administrador que não esperava [uma alteração feita por um operador](/docs/self-hosting/multi-tenancy/). Padrão: `sender_email`, então defina-o quando ninguém lê essa caixa de entrada. Os códigos de 2FA não o incluem.

`auth_username`, `auth_password`
: Credenciais, se o servidor precisar delas.

`secure`
: `true` para TLS implícito (normalmente a porta 465). Com `false`, o STARTTLS é usado sempre que o servidor o oferece (normalmente a porta 587).

O `rportd` se conecta ao servidor SMTP na inicialização para verificar as configurações, então ele precisa estar acessível nesse momento.

Um e-mail que o servidor SMTP certamente não aceitou (ele não pode ser alcançado, ou responde com um erro temporário 4xx) é enviado de novo depois de cerca de 10 e 30 segundos e, após uma resposta 4xx, mais uma vez cerca de 5 minutos depois. Até lá, ele não aparece no log de notificações. Um e-mail pelo qual alguém está esperando, como um link de cadastro, recebe em vez disso uma segunda tentativa rápida. Os códigos de 2FA são enviados uma única vez. Se a conexão cair enquanto uma mensagem está sendo entregue, ela não é enviada de novo, porque poderia chegar duas vezes.

Para enviar os códigos de 2FA por e-mail, defina `two_fa_token_delivery = 'smtp'` em `[api]`.

## Pushover {#pushover}

O [Pushover](https://pushover.net) entrega notificações push em celulares e computadores.

1. [Crie uma conta](https://pushover.net/signup) e [crie um aplicativo](https://pushover.net/apps/build) para obter um token de API.
2. Adicione os dois ao `rportd.conf`:

    ```text
    [pushover]
      api_token = "afapzrcv5801jeaw71b4odjyn1m2e5"
      user_key = "pgcjszdyures33k4m4e12e9ggc1syo"
    ```

3. Defina `two_fa_token_delivery = 'pushover'` em `[api]`.
4. Receba as mensagens com um dos [aplicativos do Pushover](https://pushover.net/clients).

## Script {#script}

Envie os códigos de 2FA com o seu próprio script, por exemplo pelo Telegram ou por outro mensageiro. Em `[api]`, defina `two_fa_token_delivery` com o caminho completo de um executável:

```text
two_fa_token_delivery = '/usr/local/bin/2fa-sender'
```

O código e o destinatário são passados em variáveis de ambiente. Para vê-las, crie `/usr/local/bin/2fa-sender`, torne-o executável com `chmod +x` e faça login:

```bash
#!/bin/bash
date > /tmp/2fa-sender.txt
printenv >> /tmp/2fa-sender.txt
```

```text
RPORT_2FA_SENDTO=email@example.com
RPORT_2FA_TOKEN_TTL=600
RPORT_2FA_TOKEN=7SM7j2
RPORT_2FA_USER_AGENT='Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:99.0) Gecko/20100101 Firefox/99.0'
RPORT_2FA_REMOTE_ADDRESS=::1
```

`RPORT_2FA_SENDTO` é o endereço de 2FA do usuário (o campo `two_fa_send_to` do armazenamento de usuários). Se o seu script precisar de um formato específico, faça a API verificá-lo quando os usuários o alterarem: `two_fa_send_to_type = 'email'` aceita somente endereços de e-mail, e `two_fa_send_to_type = 'regex'` com `two_fa_send_to_regex` aceita o que corresponder à expressão.

Se o script sair com um código diferente de `0`, a solicitação de login recebe HTTP 500 com a saída STDERR do script.

{{< hint type=tip >}}
Quando o script entregar o código a um serviço web com o curl, use `curl -f`: assim o curl sai com um código diferente de zero em qualquer erro HTTP, e o servidor informa a falha.
{{< /hint >}}

### Exemplo com o Telegram {#telegram-example}

Primeiro, [crie um bot](https://core.telegram.org/bots#6-botfather) e copie o token dele. Os usuários informam o id do chat do Telegram como endereço de 2FA.

```bash
#!/bin/sh
BOT_TOKEN="<YOUR_BOT_TOKEN>"
URL="https://api.telegram.org/bot${BOT_TOKEN}/sendMessage"
curl -fs -X POST $URL \
  -d chat_id=$RPORT_2FA_SENDTO \
  -d text="Your Procy 2FA token: $RPORT_2FA_TOKEN (valid for $RPORT_2FA_TOKEN_TTL seconds)"
```

## URL {#url}

Envie os códigos de 2FA para o seu próprio serviço web. Em `[api]`, defina `two_fa_token_delivery` com a URL dele; `base_url` também precisa estar definido:

```text
two_fa_token_delivery = 'https://2fa-sender.example.com/send'
```

O servidor faz um `POST` codificado como formulário com os campos `email` (o endereço de 2FA do usuário, que precisa ser um endereço de e-mail), `token`, `ttl` (segundos), `user_agent`, `remote_address` e `url` (o `base_url` do servidor). Qualquer resposta diferente de 2xx faz o login falhar.
