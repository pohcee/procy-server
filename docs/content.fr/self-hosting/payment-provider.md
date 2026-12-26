---
title: "Utilisation, forfaits et paiements (aperçu)"
weight: 100
slug: payment-provider
source_hash: 12dcccded15187600560aabf44481f37340b92e4dd4011473e200cc4d09e41ce
---
{{< toc >}}

Mesurez ce que chaque organisation utilise, attribuez aux organisations des forfaits avec des limites, et encaissez des
paiements via Stripe, sur un serveur auto-hébergé avec des [organisations](/docs/self-hosting/multi-tenancy/). C’est
ainsi que [procy.sh](https://procy.sh) facture (pour ses forfaits, voir [facturation et
utilisation](/docs/hosted/billing-and-usage/)) ; un serveur destiné à votre propre équipe n’en a pas besoin.

{{< hint type=caution title="Aperçu" >}}
Uniquement sur [Postgres](/docs/self-hosting/postgres/). Chaque partie est désactivée par défaut et s’appuie sur la
précédente : `[metering]` compte l’utilisation, `[billing]` (qui nécessite `[metering]`) ajoute des forfaits, des
limites et des périodes mensuelles, et `[billing] provider = "stripe"` ajoute les paiements. Un serveur sans eux
n’utilise aucune route, tâche ni table de facturation.
{{< /hint >}}

Après avoir activé l’une de ces parties, exécutez une fois de plus `rportd migrate --grant-to <application role>
--grant-device-to <device role>` : les rôles ont besoin de droits sur les fonctions par lesquelles l’utilisation et la
facturation sont écrites. Un processus dont le rôle ne les a pas refuse de démarrer.

Dans un [cluster](/docs/self-hosting/postgres/#run-several-nodes), définissez `[metering]` et `[billing]` sur chaque
processus, y compris les processus des appareils : ils comptent les octets des tunnels et appliquent les limites de
transfert. Les tâches d’arrière-plan s’exécutent sur un seul nœud à la fois.

## Mesure de l’utilisation {#usage-metering}

```toml
[metering]
  enabled = true
  flush_interval = "60s"          # fréquence à laquelle chaque processus écrit ses décomptes (de 5 s à 30 min)
  # hourly_retention = "2160h"    # utilisation horaire, transfert quotidien par appareil ; par défaut 90 jours (10 au moins)
  # daily_retention = "18600h"    # utilisation quotidienne et jours-appareils, 25 mois par défaut (au moins hourly_retention)
```

Chaque processus compte par organisation et par heure UTC :

| Mesure | Quoi |
| --- | --- |
| `tunnel_bytes_to_user`, `tunnel_bytes_to_device` | le trafic des tunnels, dans les deux sens (port, proxy HTTP, RDP/VNC, UDP) |
| `upload_bytes_to_devices` | les octets que chaque appareil lit d’un envoi (envoyé à 100 appareils : compté 100 fois) |
| `api_bytes_out` | les réponses de l’API aux requêtes de l’organisation, websockets compris ; pas les fichiers statiques |
| `jobs_command`, `jobs_script`, `jobs_library` | les tâches qu’un appareil a démarrées (une tâche pour plusieurs appareils compte une fois par appareil) |
| `device_seconds`, `devices_peak` | les appareils connectés, échantillonnés toutes les 15 s : secondes-appareils par heure et le maximum simultané |
| jours-appareils | les appareils qui ont eu une session chaque jour UTC, une fois par appareil quel que soit le nombre de nœuds qui l’ont vu |
| `monitoring_rows` | les mesures stockées, comptées une fois par jour |
| `stream_bytes_to_user` | la part de `tunnel_bytes_to_user` qui se terminait au serveur et repartait comme `api_bytes_out` (voir plus bas) |
| `desktop_seconds` | les bureaux à distance ouverts sur le site web, enregistrés ou non |
| `recording_terminal_seconds`, `recording_desktop_seconds` | la durée enregistrée |
| `agent_calls` | les appels d’outils des agents IA qui se sont exécutés |
| `recording_terminal_bytes`, `recording_desktop_bytes` | les enregistrements stockés, relevés par la maintenance horaire : la valeur la plus élevée du jour |
| `shared_storage_bytes` | les octets conservés dans le [stockage Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), mesurés toutes les heures : la valeur la plus élevée du jour |
| `shared_storage_download_bytes`, `shared_storage_requests` | octets téléchargés du stockage Procy et requêtes, d’après les journaux d’utilisation du bucket |

Chaque processus écrit ses décomptes tous les `flush_interval`, avec une clé unique ; les nouvelles tentatives ne
comptent donc jamais deux fois. Les processus des appareils les transmettent par leur file d’envoi.

Les administrateurs voient l’utilisation de leur organisation sur la page **Utilisation** (`GET
/api/v1/usage?from&to&granularity=hour|day|month`) ; les opérateurs voient celle de chaque organisation dans la console
(`GET /api/v1/operator/usage`, et `/operator/organizations/{id}/usage`). Lorsque la mesure est activée, chaque tunnel
affiche aussi dans l’API ses octets jusqu’à présent.

Précision de la mesure :

* Les octets sont des octets de charge utile : l’encapsulation TLS, websocket et SSH (quelque 5 à 10 %) n’est pas comptée.
* Un processus qui s’arrête brutalement perd au plus un intervalle d’écriture de décomptes, plus ce que sa file d’envoi
  n’a pas transmis. Les pertes ne font que sous-estimer.
* `devices_peak` est le décompte le plus élevé d’un nœud, pas du cluster ; les jours-appareils et `device_seconds` s’additionnent correctement entre les nœuds.
* Les octets stockés sont indiqués en octets-mois : la valeur la plus élevée de chaque jour divisée par le nombre de
  jours de son mois, le tout additionné. Un Gio conservé pendant un mois entier vaut un Gio-mois, quelle que soit la
  valeur la plus élevée du mois. Un jour où la maintenance ne s’est pas exécutée compte comme rien de stocké.
* Un nœud 0.37 dans le cluster ne compte aucune des nouvelles mesures. Les flux qui le traversent comptent deux fois
  dans l’estimation du trafic sortant tant que tous les nœuds ne sont pas mis à jour.

### Estimations de coûts pour les opérateurs {#cost-estimates-for-operators}

La page d’utilisation des opérateurs estime ce que chaque organisation vous coûte, pour servir de base à vos prix. Il
s’agit d’une estimation réservée aux opérateurs de la plateforme : rien n’est facturé sur cette base, et les
organisations ne voient jamais les tarifs ni les coûts.

```toml
[metering]
  enabled = true
  egress_cost_per_gib = 0.12              # USD par Gio envoyé par les serveurs
  database_cost_per_gib_month = 0.17      # USD par Gio-mois dans la base de données : enregistrements de terminal
  object_cost_per_gib_month = 0.02        # USD par Gio-mois hors base : enregistrements de bureau, stockage Procy
  [metering.fixed_monthly_costs]          # USD par mois qu’aucune organisation ne cause seule, affichés à part
    servers = 26.00
    database = 30.00
    load_balancer = 18.00
```

Les tarifs n’ont pas de valeur par défaut : les prix varient selon le fournisseur et la région, et un tarif deviné
afficherait un coût erroné. Une partie sans tarif n’affiche aucun coût, pas plus que le total, tant que vous n’en
définissez pas ; sur la page, vous pouvez aussi essayer d’autres tarifs. `egress_cost_per_gib` se rabat sur `[billing]
egress_cost_per_gib`. Utilisez les prix catalogue actuels de votre fournisseur, en USD, entre 0 et 1000. Les noms des
coûts fixes sont composés de lettres minuscules, de chiffres, d’espaces, de `.`, `_` ou `-` ; 20 au plus.

Ce que compte chaque partie :

* **Trafic sortant** : tout ce que les serveurs envoient, une seule fois : les octets des tunnels dans les deux sens,
  les envois lus par les appareils et les octets de l’API (le site web, l’API, `procy connect`), sans
  `stream_bytes_to_user` : les octets des terminaux, bureaux et lecteurs sur le site web, de `procy connect` et des
  outils HTTP des agents arrivent depuis l’appareil, et le serveur les renvoie comme octets d’API ; additionner les deux
  les compterait donc deux fois. Le trafic entre nœuds et les paliers gratuits ne sont pas pris en compte.
* **Base de données** : les enregistrements de terminal stockés, en Gio-mois.
* **Stockage objet** : les enregistrements de bureau et les fichiers du stockage Procy stockés, en Gio-mois. Les téléchargements et les
  requêtes du stockage Procy sont mesurés, mais n’ont pas de tarif ici.

Les coûts fixes sont listés à part et jamais répartis entre les organisations. La page exporte les chiffres au format CSV.

Revenir à la version 0.37 ne nécessite rien pour la mesure : les fonctions de la base de données répondent comme avant
pour toutes les mesures que connaît la 0.37, et la 0.37 ignore les nouvelles mesures et les paramètres de coût.

## Forfaits et limites {#plans-and-limits}

```toml
[billing]
  enabled = true
  provider = "none"                      # forfaits, limites et périodes sans paiements
  plans_file = "/etc/rport/plans.toml"   # privé : noms, prix, quotas, tarifs
  overage_review_above = 100.00          # retenir pour un opérateur un mois clos avec plus de dépassement (USD)
  # implausible_growth_factor = 20       # ne pas plafonner sur une heure valant ce multiple de l’heure moyenne du mois
  # egress_cost_per_gib = 0.13           # valeur de repli de [metering] egress_cost_per_gib
```

Lorsque la facturation est activée, chaque organisation sans enregistrement de facturation en reçoit un sur le forfait
gratuit, mais sans forfait choisi : elle est mesurée et affichée, sans limites de transfert, et sa limite d’appareils
reste inchangée. Dès qu’un opérateur définit son forfait, les limites du forfait s’appliquent et la limite d’appareils
suit le forfait. Une limite d’appareils définie ensuite à la main (`rportd org set-limit`) est conservée jusqu’au
changement de forfait. Les nouvelles organisations issues de l’inscription démarrent sur l’essai.

### Le fichier des forfaits {#the-plans-file}

Les nombres sont des exemples. Les tailles s’expriment en `B`, `KiB` … `TiB` (ou `KB` … `TB`), les débits en bits par
seconde (`kbit`, `Mbit`, `Gbit`), les prix en USD. Les clés inconnues sont refusées.

```toml
free_plan = "free"            # les organisations sans enregistrement y sont ; pas de prix, overage = "cap"

[trial]                       # l’essai d’une nouvelle organisation, plafonné ainsi sans moyen de paiement enregistré
  plan = "team"
  days = 14
  max_clients = 25
  transfer = "25GiB"

[[plan]]
  id = "free"
  name = "Free"
  max_clients = 10            # la limite d’appareils suit le forfait
  transfer_base = "10GiB"
  overage = "cap"             # le plafond strict s’applique à hard_cap pour cent (100 par défaut)
  tunnel_rate_limit = "2Mbit" # chaque connexion de tunnel, dans chaque sens
  throttle_rate = "256kbit"   # au-delà du plafond strict

[[plan]]
  id = "team"
  name = "Team"
  base_price = 49.00          # par mois, inclut included_devices
  included_devices = 50
  price_per_device = 0.80     # chaque appareil facturable au-delà
  transfer_base = "250GiB"    # quota = base + par appareil × appareils facturables
  transfer_per_device = "5GiB"
  overage = "bill"            # au-delà du quota : overage_price_per_gib ; pas de plafond strict sauf limite de dépenses
  overage_price_per_gib = 0.20
  soft_cap = 80               # pour cent : les administrateurs sont avertis
  provider_prices = { base = "price_…", devices = "price_…", overage = "price_…" }   # Stripe uniquement
```

Le catalogue public des forfaits pour une page d’accueil est `GET /api/v1/plans` (sans les ID du fournisseur).

### Statut de facturation {#billing-status}

| Statut | Facturé | Remarques |
| --- | --- | --- |
| `paying` | oui | la valeur par défaut ; sur le forfait gratuit, cela ne représente rien |
| `trial` | non, jusqu’à `trial_ends_at` | ensuite payant sur le même forfait avec un moyen de paiement, sinon le forfait gratuit |
| `exempt` | jamais | nécessite un motif ; `exempt_limits = "plan"` conserve les limites du forfait, `"none"` les lève |
| `comped` | non, jusqu’à `comped_until` (le dernier jour gratuit) | ensuite comme un essai qui se termine |

Les opérateurs définissent les forfaits et statuts dans la console ou en ligne de commande ; chaque modification est
écrite dans les journaux d’audit de `_system` et de l’organisation :

```shell
rportd org set-plan acme team
rportd org set-billing acme trial --trial-ends 2026-12-08
rportd org set-billing partner exempt --reason "reseller partner" --exempt-limits none
rportd org set-billing acme comped --comped-until 2027-03-31 --reason "launch customer"
rportd org lift-cap acme --until 2026-12-01      # ou --end, --extra-transfer 50GiB, --clear-fail-open
rportd org billing [acme]                        # toutes les organisations, ou une seule avec ses périodes closes
rportd org approve-period acme 2026-11           # libérer une période retenue
```

### Limites de transfert {#transfer-limits}

Toutes les 5 minutes, un nœud compare le transfert de chaque organisation pour le mois en cours (octets des tunnels dans
les deux sens plus octets des envois) à son quota :

| État | Quand | Effet |
| --- | --- | --- |
| `normal` | sous le plafond souple | aucun |
| `soft` | à `soft_cap` pour cent | les administrateurs sont avertis |
| `over` | au-delà de 100 % sur un forfait qui facture le dépassement | avertissement ; le dépassement s’accumule |
| `capped` | au plafond strict | avertissement ; tunnels ralentis à `throttle_rate` ; les nouveaux tunnels et envois reçoivent 403 `ERR_CODE_TRANSFER_LIMIT` |

Le plafond strict est de `hard_cap` pour cent sur les forfaits `cap` (Free, et les essais sans moyen de paiement), et
correspond à la limite de dépenses de l’organisation sur les forfaits qui facturent le dépassement. Les administrateurs
définissent une limite de dépenses sur la page **Facturation** (`PUT /api/v1/billing/spending-limit`).

Les sessions des appareils ne sont jamais fermées et les tunnels ouverts jamais coupés : les commandes, scripts,
planifications, la supervision et les mises à jour continuent de fonctionner. Chaque connexion de tunnel est aussi
limitée au `tunnel_rate_limit` du forfait, par sens et par nœud. Les avertissements sont envoyés par e-mail une fois par
type et par mois ; les essais et périodes offertes sans moyen de paiement sont annoncés 14 et 3 jours avant leur fin.

**En cas de doute, l’accès reste ouvert.** Le plafond strict n’est pas appliqué tant que la mesure est bloquée
(l’utilisation la plus récente d’une organisation date de plus de 2 heures), ou lorsque la dernière heure d’une
organisation a transféré plus de `implausible_growth_factor` fois son heure moyenne (au moins 10 Gio). L’état est alors
`over`, avec `fail_open` qui en indique la raison. Un mois resté ouvert de cette façon le reste jusqu’à ce qu’un
opérateur l’ait vérifié et exécute `rportd org lift-cap <id> --clear-fail-open` ; les opérateurs reçoivent un e-mail une
fois par organisation et par mois. Un processus qui ne peut pas lire les limites conserve les dernières pendant une
heure, puis n’applique plus que les débits par tunnel.

### Périodes de facturation {#billing-periods}

Deux heures après la fin d’un mois (UTC), celui-ci est clos pour chaque organisation avec des quantités figées : les
appareils facturables (la moyenne des décomptes quotidiens d’appareils, arrondie au supérieur) et le jour de pointe, le
transfert par type, le quota et le dépassement (en Gio entiers, arrondis au supérieur), et les montants aux prix du
forfait. Le premier mois est calculé au prorata à partir du jour où la facturation a commencé. L’utilisation qui arrive
après la clôture est affichée mais jamais facturée. Un mois est clos avec le statut et le forfait en vigueur à sa fin.

| État de la période | Signification |
| --- | --- |
| `ready` | à facturer |
| `held` | dépassement supérieur à `overage_review_above` ; attend l’approbation d’un opérateur |
| `not_charged` | essai ou période offerte pendant tout le mois, ou rien à facturer |
| `never_charged` | exonérée |
| `reported` | transmise au prestataire de paiement |

Les administrateurs voient leur forfait, l’utilisation par rapport au quota et les périodes closes sur la page
**Facturation** (`GET /api/v1/billing`, `/billing/periods`). Les opérateurs voient ceux de chaque organisation dans la
console (`/api/v1/operator/billing…`). Les enregistrements de facturation d’une organisation supprimée sont conservés,
détachés, à des fins comptables.

## Paiements avec Stripe {#payments-with-stripe}

Avec `provider = "stripe"`, les organisations sur un forfait payant paient via Stripe. L’utilisation mesurée par le
serveur reste la référence : il transmet chaque mois clos à Stripe, et Stripe en fait une facture, encaisse l’argent et
calcule la taxe sur les ventes. Les organisations exonérées ne sont jamais transmises à Stripe.

```toml
[billing]
  enabled = true
  provider = "stripe"
  plans_file = "/etc/rport/plans.toml"
  stripe_secret_key_file = "/run/secrets/stripe-key"          # clé secrète ou restreinte
  stripe_webhook_secret_file = "/run/secrets/stripe-webhook"   # le secret de signature du point de terminaison, whsec_…
  return_url = "https://procy.example.com/billing"             # le paiement et le portail reviennent ici
  # stripe_automatic_tax = true                                # Stripe Tax dans le paiement (activé par défaut)
  # grace_days = 14                                            # service complet après un échec de paiement
  # read_only_days = 14                                        # puis lecture seule, puis suspension proposée
```

Les secrets ne sont lus que dans des fichiers, jamais dans le fichier de configuration, la base de données ou
l’interface, et ne sont jamais consignés. Dans un cluster, seuls les processus de l’API ont besoin des paramètres
Stripe ; les processus des appareils conservent `provider = "none"`.

### Configurer Stripe {#set-up-stripe}

Le serveur crée les clients, les sessions de paiement, les sessions de portail et les événements de compteur. Il ne crée
jamais de produits, de prix ni de compteurs ; configurez-les vous-même :

1. **Compteurs** (meters), un par mesure, agrégation *sum*, clés de charge utile par défaut (`stripe_customer_id`,
   `value`) : les appareils supplémentaires (appareils facturables au-delà de ceux inclus dans le forfait) et les Gio de
   dépassement. Tous les forfaits peuvent les partager.
2. **Prix** par forfait : un prix de base mensuel sous licence, et des prix mesurés pour les appareils supplémentaires
   et le dépassement, adossés aux compteurs. Placez leurs ID dans le `provider_prices` du forfait.
3. **Un point de terminaison webhook** à `https://<server>/api/v1/billing/webhook` avec les événements
   `checkout.session.completed`, `customer.subscription.created`, `customer.subscription.updated`,
   `customer.subscription.deleted`, `customer.subscription.trial_will_end`, `invoice.paid` et `invoice.payment_failed`.
   Fixez-le sur une version d’API de la série de versions du serveur (`2026-10-28.endive` ou une version `.endive`
   ultérieure) : les événements d’une autre série sont refusés avec 400 et retentés par Stripe.
4. **Un délai de grâce avant finalisation des factures** (Billing → Invoice settings) d’**au moins 6 heures**
   (jusqu’à 72) pour les factures de cycle d’abonnement avec des prix mesurés. L’utilisation ne compte sur une facture mensuelle
   que si elle arrive avant la finalisation de la facture, par défaut une heure après la fin du mois ; le serveur clôt
   le mois deux heures après sa fin et le transmet dans les 15 minutes suivantes. Sans ce délai, l’utilisation est
   enregistrée dans Stripe mais pas facturée.
5. **Les inscriptions Stripe Tax** pour les territoires où vous collectez la taxe, et le **portail client** (moyens de
   paiement, factures, numéros fiscaux, résiliation). Les changements de forfait passent par le serveur, afin que les
   limites changent avec le prix.

### Fonctionnement {#how-it-works}

* **Paiement.** Un administrateur de l’organisation choisit un forfait sur la page **Facturation**. Le serveur crée le
  client Stripe et une session de paiement d’abonnement, dont le cycle de facturation est ancré au 1er du mois suivant
  (UTC), avec le premier mois partiel calculé au prorata, Stripe Tax activé, adresse de facturation et numéros fiscaux
  collectés. Avec un abonnement actif, un nouveau forfait remplace immédiatement les prix de l’abonnement.
* **Utilisation à terme échu.** Pour chaque période close prête à être facturée, un événement de compteur par
  organisation et par mesure (appareils supplémentaires, Gio de dépassement) avec l’identifiant
  `procy:<organization>:<metric>:<YYYY-MM-01>`. Les quantités nulles ne sont pas envoyées ; les périodes retenues
  attendent un opérateur.
* **Rapprochement.** Chaque jour, chaque transmission est comparée au récapitulatif des événements de compteur de
  Stripe : une égalité donne `confirmed` ; une absence au bout de 6 heures entraîne un nouvel envoi avec le même
  identifiant ; tout autre cas est un `mismatch` pour les opérateurs, jamais corrigé automatiquement.
* **Les webhooks** ne portent pas de session : l’en-tête `Stripe-Signature` est vérifié (5 minutes de tolérance) avant
  toute analyse. Chaque ID d’événement est enregistré dans la même transaction que celle qui l’applique ; une répétition
  ne change donc rien et un échec est retenté par Stripe. Les événements d’abonnement arrivant dans le désordre sont
  ignorés. Les modifications sont consignées dans l’audit avec l’auteur `billing:stripe` et l’ID de l’événement.
* **Relance.** Un échec de paiement ouvre `grace_days` de service complet et envoie un e-mail aux administrateurs de
  l’organisation. Ensuite, l’organisation passe en **lecture seule** : les utilisateurs se connectent et voient tout,
  mais toute modification est refusée avec 403 `ERR_CODE_BILLING_READ_ONLY` (pas de nouvelles tâches, tunnels, envois ni
  modifications de configuration ; les exécutions planifiées sont suspendues). Les appareils restent connectés, les
  tunnels ouverts restent actifs et le portail client continue de fonctionner. Après `read_only_days` de plus, **la
  suspension est proposée** aux opérateurs, qui la confirment. Un paiement réussi rétablit tout immédiatement. Un
  abonnement résilié fait passer l’organisation au forfait gratuit, jamais à la suspension.

### API {#api}

| Méthode | Chemin | Pour |
| --- | --- | --- |
| `POST` | `/billing/webhook` | Stripe (signature vérifiée, sans session) |
| `GET` | `/billing/payment` | administrateurs : abonnement, moyen de paiement, état d’impayé |
| `GET` | `/billing/invoices?limit` | administrateurs : les dernières factures, avec des liens vers les pages de Stripe |
| `POST` | `/billing/portal` | administrateurs : un lien vers le portail client de Stripe |
| `POST` | `/billing/checkout` `{"plan": "team"}` | administrateurs : un lien de paiement, ou le forfait modifié sur place |
| `GET` | `/operator/billing/provider/accounts` | opérateurs : le client, l’abonnement et l’état de relance de chaque organisation |
| `GET` | `/operator/billing/provider/reports?period=YYYY-MM` | opérateurs : l’utilisation transmise et son rapprochement |
| `GET` | `/operator/billing/provider/stats` | opérateurs : les compteurs de webhooks et de transmissions de ce nœud |
| `POST` | `/operator/billing/provider/accounts/{id}/restore` | opérateurs : sortir de la lecture seule sans paiement |
| `POST` | `/operator/billing/provider/accounts/{id}/confirm-suspension` | opérateurs : suspendre une organisation dont la suspension est proposée |
