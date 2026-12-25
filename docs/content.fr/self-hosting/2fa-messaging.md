---
title: "E-mails et messages 2FA"
weight: 90
slug: 2fa-messaging
source_hash: 109dcda1e2965d7ce45d68d211f636b5dd278461961593a062820700ac308973
---
{{< toc >}}

Configurez la manière dont un serveur auto-hébergé envoie des messages : e-mails par SMTP, notifications push par Pushover, ou votre propre script ou service web. Sur [procy.sh](https://procy.sh), c’est déjà fait pour vous.

Le serveur envoie des messages pour :

* l’[authentification à deux facteurs](/docs/self-hosting/user-authentication/#two-factor-auth) : le code de vérification envoyé à la connexion, par la méthode choisie avec `two_fa_token_delivery` dans `[api]` ;
* sur [Postgres](/docs/self-hosting/postgres/) : les liens d’inscription et de confirmation d’adresse e-mail, les [avis de suppression](/docs/self-hosting/multi-tenancy/#leaving) et les [avis de facturation](/docs/self-hosting/payment-provider/), toujours par e-mail.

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
: Le serveur SMTP et le port, séparés par deux-points. Obligatoire.

`sender_email`
: L’adresse d’expédition des e-mails du serveur. Obligatoire.

`reply_to`
: L’adresse à laquelle arrivent les réponses aux e-mails, par exemple celle d’un administrateur qui ne s’attendait pas à [une modification par un opérateur](/docs/self-hosting/multi-tenancy/). Par défaut : `sender_email` ; définissez-la donc lorsque personne ne lit cette boîte. Les codes 2FA ne la comportent pas.

`auth_username`, `auth_password`
: Les identifiants, si le serveur en a besoin.

`secure`
: `true` pour le TLS implicite (généralement le port 465). Avec `false`, STARTTLS est utilisé dès que le serveur le propose (généralement le port 587).

`rportd` se connecte au serveur SMTP au démarrage pour vérifier les paramètres ; celui-ci doit donc être joignable à ce moment-là.

Un e-mail que le serveur SMTP n’a certainement pas accepté (il est injoignable, ou répond par une erreur temporaire 4xx) est renvoyé au bout d’environ 10 et 30 secondes, et après une réponse 4xx une fois de plus environ 5 minutes plus tard. D’ici là, il ne figure pas dans le journal des notifications. Un e-mail que quelqu’un attend, comme un lien d’inscription, bénéficie plutôt d’un second essai rapide. Les codes 2FA ne sont envoyés qu’une fois. Si la connexion est interrompue pendant la remise d’un message, celui-ci n’est pas renvoyé, car il pourrait arriver deux fois.

Pour envoyer les codes 2FA par e-mail, définissez `two_fa_token_delivery = 'smtp'` dans `[api]`.

## Pushover {#pushover}

[Pushover](https://pushover.net) envoie des notifications push sur les téléphones et les ordinateurs.

1. [Créez un compte](https://pushover.net/signup), puis [créez une application](https://pushover.net/apps/build) pour obtenir un jeton d’API.
2. Ajoutez les deux à `rportd.conf` :

    ```text
    [pushover]
      api_token = "afapzrcv5801jeaw71b4odjyn1m2e5"
      user_key = "pgcjszdyures33k4m4e12e9ggc1syo"
    ```

3. Définissez `two_fa_token_delivery = 'pushover'` dans `[api]`.
4. Recevez les messages avec l’une des [applications Pushover](https://pushover.net/clients).

## Script {#script}

Envoyez les codes 2FA avec votre propre script, par exemple via Telegram ou une autre messagerie. Dans `[api]`, définissez `two_fa_token_delivery` sur le chemin complet d’un exécutable :

```text
two_fa_token_delivery = '/usr/local/bin/2fa-sender'
```

Le code et le destinataire sont transmis dans des variables d’environnement. Pour les voir, créez `/usr/local/bin/2fa-sender`, rendez-le exécutable avec `chmod +x`, et connectez-vous :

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

`RPORT_2FA_SENDTO` est l’adresse 2FA de l’utilisateur (le champ `two_fa_send_to` du stockage des utilisateurs). Si votre script attend un format particulier, faites-le vérifier par l’API lorsque les utilisateurs la modifient : `two_fa_send_to_type = 'email'` n’accepte que des adresses e-mail, et `two_fa_send_to_type = 'regex'` avec `two_fa_send_to_regex` accepte ce qui correspond à l’expression.

Si le script se termine avec un code autre que `0`, la demande de connexion reçoit une erreur HTTP 500 avec la sortie STDERR du script.

{{< hint type=tip >}}
Lorsque le script transmet le code à un service web avec curl, utilisez `curl -f` : curl se termine alors avec un code non nul en cas d’erreur HTTP, et le serveur signale l’échec.
{{< /hint >}}

### Exemple avec Telegram {#telegram-example}

[Créez d’abord un bot](https://core.telegram.org/bots#6-botfather) et copiez son jeton. Les utilisateurs saisissent leur chat id Telegram comme adresse 2FA.

```bash
#!/bin/sh
BOT_TOKEN="<YOUR_BOT_TOKEN>"
URL="https://api.telegram.org/bot${BOT_TOKEN}/sendMessage"
curl -fs -X POST $URL \
  -d chat_id=$RPORT_2FA_SENDTO \
  -d text="Your Procy 2FA token: $RPORT_2FA_TOKEN (valid for $RPORT_2FA_TOKEN_TTL seconds)"
```

## URL {#url}

Envoyez les codes 2FA à votre propre service web. Dans `[api]`, définissez `two_fa_token_delivery` sur son URL ; `base_url` doit aussi être défini :

```text
two_fa_token_delivery = 'https://2fa-sender.example.com/send'
```

Le serveur effectue un `POST` encodé comme un formulaire, avec les champs `email` (l’adresse 2FA de l’utilisateur, qui doit être une adresse e-mail), `token`, `ttl` (en secondes), `user_agent`, `remote_address` et `url` (le `base_url` du serveur). Toute réponse autre que 2xx fait échouer la connexion.
