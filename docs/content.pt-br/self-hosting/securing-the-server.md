---
title: "Proteger o servidor"
weight: 40
slug: securing-the-server
source_hash: 1ca2d0845c4b3c2eac486d5c598b399fa23531201739c77fdcde10b163335f14
---
{{< toc >}}

Reforce a segurança de um servidor Procy auto-hospedado: o que ele protege por padrão e o que acrescentar. No [procy.sh](https://procy.sh), isso já está feito para você.

Um servidor normalmente expõe duas portas TCP à internet:

* o **listener de clientes** (`[server] address`, porta 8080 por padrão), onde os clientes se conectam;
* a **API** (`[api] address`), que também serve a interface web.

As duas exigem autenticação, então senhas fortes mantêm você seguro. Mesmo assim, as tentativas de login custam algum trabalho ao servidor, então ele desacelera e bloqueia quem tenta adivinhar senhas, e você pode bloqueá-los no nível da rede com o [fail2ban](https://www.fail2ban.org/).

## Segredos {#secrets}

O `rportd` se recusa a iniciar com os marcadores e valores de exemplo do `rportd.example.conf` e desta documentação (`<YOUR_SEED>`, `<YOUR_SECRET>`, o segredo JWT de exemplo documentado, `admin:foobaz`, `clientAuth1:1234`), e com um `jwt_secret` com menos de 16 caracteres.

Se o `jwt_secret` estiver vazio, o `rportd` gera um na primeira inicialização e o salva como `rportd-jwt-secret.txt` (modo 0600) no diretório de dados. Mantenha esse arquivo privado e faça backup dele junto com o resto do diretório de dados. Defina o `jwt_secret` você mesmo somente quando vários servidores precisarem aceitar os mesmos tokens (por exemplo com `openssl rand -hex 32`); no [Postgres](/docs/self-hosting/postgres/), ele é obrigatório.

## O listener de clientes {#the-client-listener}

### Proteção padrão {#default-protection}

Estes padrões em `[server]` protegem contra a adivinhação de senhas:

```text
  ## Os clientes esperam esse número de segundos entre logins com falha, por client auth id.
  #client_login_wait = 2.0
  ## Após esse número de logins com falha seguidos, o IP de origem é bloqueado por ban_time segundos (HTTP 423).
  #max_failed_login = 5
  #ban_time = 3600
```

Os contadores só são zerados com um login bem-sucedido ou um reinício. Os bloqueios são por endereço IP: se vários clientes compartilham uma mesma conexão com a internet e um deles tem uma senha errada, os outros também são bloqueados quando se reconectam. Se todos os clientes chegam por meio de um balanceador de carga, eles compartilham o endereço dele; defina `max_failed_login = 0` para desativar o bloqueio por IP nesse caso (a espera por id continua valendo).

{{< hint type=note >}}
Logins recusados não são erros, então não são registrados no nível de log `error`. Defina `log_level = "info"` em `[logging]` para vê-los, o que o fail2ban também exige.
{{< /hint >}}

### Bloquear com o fail2ban {#ban-with-fail2ban}

Dois tipos de visitantes merecem ser bloqueados na porta de clientes:

* **Quem tenta adivinhar senhas.** O log mostra `Failed login attempt for client auth id "abc", forcing to wait for 2s (<ip>)` e, depois do bloqueio, `Maximum of 5 login attempts reached. Visitor (<ip>) banned.`
* **Scanners.** A internet está cheia de scanners procurando aplicações web vulneráveis. Eles recebem HTTP 404 na porta de clientes, o que um cliente Procy nunca recebe, então qualquer IP que cause um 404 pode ser bloqueado. Encontre-os com `egrep " 404 [0-9]+\w+ \(.*\)" /var/log/rport/rportd.log`.

Crie o filtro `/etc/fail2ban/filter.d/rportd-client-connect.conf`:

```text
# Filtro do Fail2Ban para o listener de clientes do rportd
[Definition]
failregex = 404 [0-9]+\w+ \(<HOST>\)
            Failed login attempt for client auth id .* \(<HOST>\)$
            Visitor \(<HOST>\) banned
```

Teste-o:

```shell
fail2ban-regex /var/log/rport/rportd.log /etc/fail2ban/filter.d/rportd-client-connect.conf
```

A saída conta as linhas correspondentes, ou seja, as requisições que seriam bloqueadas. Depois, crie a jail `/etc/fail2ban/jail.d/rportd-client-connect.conf`. Defina `port` com a porta do seu listener de clientes (`grep "address =" /etc/rport/rportd.conf`):

```text
[rportd-client-connect]
enabled  = true
port     = 8080
filter   = rportd-client-connect
logpath  = /var/log/rport/rportd.log
# bloquear um IP por uma hora após duas correspondências em 20 segundos
maxretry = 2
findtime = 20
bantime  = 3600
```

Reinicie o fail2ban com `systemctl restart fail2ban` e verifique a jail com `fail2ban-client status rportd-client-connect`.

{{< hint type=caution >}}
O fail2ban vem com muitas regras padrão, e a jail de SSH vem ativada por padrão. Para executar somente a jail `rportd-client-connect`, mantenha somente o arquivo dela em `/etc/fail2ban/jail.d/` (no Debian, exclua ou comente o `defaults-debian.conf`). `fail2ban-client status` mostra quais jails estão ativas.
{{< /hint >}}

## A API {#the-api}

### Usar HTTPS {#use-https}

Nunca exponha a API e a interface web por HTTP simples. Use o [suporte a HTTPS ou ACME](/docs/self-hosting/securing-rportd-with-https/) integrado, ou um proxy reverso com TLS.

### Adivinhação de senhas {#password-guessing}

A API tem a sua própria proteção em `[api]`:

```text
  ## Os usuários esperam esse número de segundos entre logins com falha, por nome de usuário.
  #user_login_wait = 2.0
  ## Após esse número de logins com falha, o IP de origem é bloqueado por ban_time segundos.
  #max_failed_login = 5
  #ban_time = 3600
```

Os bloqueios são por endereço IP. Atrás de um proxy reverso, liste o proxy em `trusted_proxies`; caso contrário, todos os usuários compartilham o endereço do proxy e os logins com falha de um usuário bloqueiam todo mundo. Veja [atrás de um proxy reverso](/docs/self-hosting/securing-rportd-with-https/#behind-a-reverse-proxy).

Para uma camada extra, ative a [autenticação de dois fatores](/docs/self-hosting/user-authentication/#two-factor-auth), ou deixe os usuários [entrarem com Google ou Microsoft](/docs/self-hosting/oidc/), que aplicam o seu próprio segundo fator (a verificação em duas etapas do Google, a autenticação multifator da Microsoft).

### Usuários e permissões {#users-and-permissions}

* Os usuários que não são administradores só podem usar o que os seus grupos de usuários permitem. Se o armazenamento de usuários não consegue guardar permissões de grupo (um `auth_file` JSON ou um único usuário), somente os administradores podem executar comandos e scripts, criar túneis ou usar o cofre, o agendador e os envios. Veja o [modelo de permissões](/docs/hosted/permissions-model/).
* Com a [autenticação delegada](/docs/self-hosting/user-authentication/#delegated-authentication), o `auth_header` só é aceito de `trusted_proxies`, e os usuários só são criados na hora com `create_missing_users = true`.
* As novas senhas precisam ter pelo menos `password_min_length` caracteres (14 por padrão) e passar na verificação `password_zxcvbn_minscore`.
* Excluir um usuário encerra as sessões dele e revoga os tokens de API dele na hora.

### Log de auditoria {#audit-log}

Toda ação pela API é gravada no log de auditoria (`enable_audit_log`, ativado por padrão). Defina `use_ip_obfuscation = true` se armazenar endereços IP completos entrar em conflito com as suas regras de privacidade.

## Portas de túneis {#tunnel-ports}

Todo [túnel de porta](/docs/remote-access/managing-tunnels/) abre uma porta pública no servidor, na faixa de `[server] used_ports`, protegida apenas pela sua lista de IPs. As pessoas não precisam delas: o `procy` e o site se conectam por meio de um login, pela porta da API.

* **Deixe as organizações desativá-las.** Cada organização escolhe Desativado, Com uma lista de IPs (nenhuma entrada maior que /8 para IPv4, /32 para IPv6) ou Abertas a todos na sua página Organização. `[public_ports] max` no `rportd.conf` limita a escolha para todas elas; veja [portas públicas](/docs/self-hosting/fine-tuning-the-server/#public-ports). Com `max = "off"`, feche também a faixa de túneis no firewall.
* **Uma lista de IPs permite por endereço.** Todos atrás de um endereço permitido entram, como todos os computadores atrás do endereço de NAT de um escritório.
* **Acompanhe-as** na [atividade dos túneis](/docs/remote-access/tunnel-activity/): quem se conectou, de onde, e os túneis abertos a qualquer endereço.

## O que um dispositivo recusa {#what-a-device-refuses}

O próprio `rport.conf` de um dispositivo pode recusar as conexões que o servidor faz por conta própria (`accept_from_server = false`: o terminal, a área de trabalho e os arquivos do site, as unidades, os túneis de porta) e as conexões do `procy` das pessoas (`accept_people = false`). O dispositivo aplica isso, faça o servidor o que fizer. Comandos, scripts e o recebimento de arquivos não são afetados. Para manter de fora um servidor sob o controle de outra pessoa, um local define os dois como `false`. Veja [o que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts).
