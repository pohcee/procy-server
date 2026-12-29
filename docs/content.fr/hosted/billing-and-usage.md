---
title: "Facturation et utilisation"
weight: 50
slug: billing-and-usage
source_hash: d58ff828478d1c59e258f7844155590b10a4e3f45f07a58845d7573996553097
---
{{< toc >}}

Cette page présente les forfaits de Procy hébergé, l’essai gratuit, la façon de payer et ce qu’affiche la page Utilisation. Elle s’adresse
aux administrateurs d’organisation sur procy.sh. Seuls les membres d’**Administrateurs** voient les pages **Facturation** et **Utilisation**.
Les serveurs auto-hébergés n’ont pas de facturation, sauf si leur opérateur la met en place ; voir
[Paiements avec Stripe](/docs/self-hosting/payment-provider/).

{{< hint type=note title="Aperçu" >}}
Procy hébergé est en préversion. Les forfaits et les prix peuvent changer.
{{< /hint >}}

## Forfaits {#plans}

Les forfaits et prix actuels figurent sur la page d’accueil de [procy.sh](https://procy.sh). Un forfait définit :

- un **prix mensuel**, qui inclut un certain nombre d’appareils, plus un prix pour chaque appareil au-delà ;
- le nombre maximal d’appareils que vous pouvez enregistrer ;
- un **volume de transfert inclus** : la quantité de données que les tunnels et les envois de fichiers peuvent faire transiter chaque mois ;
- ce qui se passe au-delà de ce volume : avec certains forfaits, vous payez le transfert supplémentaire (**dépassement**), avec d’autres, le transfert est
  plafonné.

L’essai inclut toutes les fonctionnalités : appareils, commandes, scripts, tunnels, planifications, coffre-fort et membres de l’équipe.

### Ce qui compte comme un appareil {#what-counts-as-a-device}

Un appareil compte pour une journée (UTC) s’il a été connecté à un moment quelconque de cette journée. Les appareils enregistrés qui ne se
connectent jamais ne comptent pas. Vos **appareils facturables** du mois sont la moyenne des décomptes quotidiens, arrondie à l’entier supérieur, de sorte qu’un
appareil allumé une partie du mois seulement ne coûte qu’une partie du mois.

### Ce qui compte comme transfert {#what-counts-as-transfer}

Le transfert correspond à ce que vos tunnels transportent dans les deux sens, plus les fichiers que vous envoyez aux appareils. Les commandes, scripts,
planifications, la supervision et l’interface web elle-même n’en font pas partie.

Le [stockage cloud](/docs/remote-access/cloud-storage/) n’en fait pas partie non plus, et ne coûte rien dans Procy : ses fichiers passent
directement entre vos appareils et votre propre bucket Google Cloud Storage, jamais par Procy. Google vous facture le bucket,
ses requêtes et son trafic sortant.

### Stockage Procy {#procy-storage}

Le [stockage partagé](/docs/remote-access/shared-storage/) dans le **Stockage Procy** est conservé dans un bucket que Procy gère ; il
est donc mesuré par organisation : le maximum stocké chaque jour, les octets qui en sont téléchargés, et les requêtes qui lui sont
adressées. Ces chiffres seront facturés ; ni la façon ni le prix ne sont encore décidés, et rien n’est facturé pour eux aujourd’hui.
Le stockage partagé dans votre propre bucket n’est pas mesuré : Google vous le facture. Aucun des deux ne compte dans le transfert.

## L’essai gratuit {#the-free-trial}

Chaque nouvelle organisation commence par un essai gratuit. Vous n’avez pas besoin de moyen de paiement pour démarrer. La page de facturation indique combien
de jours il reste, et une bannière le rappelle aux administrateurs 14 jours et 3 jours avant la fin.

À la fin de l’essai :

- si un moyen de paiement est enregistré, l’organisation continue avec son forfait et est facturée mensuellement ;
- sinon, elle passe au forfait gratuit, avec ses limites plus basses. Rien n’est supprimé. Les appareils au-delà de la limite du forfait
  gratuit ne peuvent pas se connecter tant que vous n’avez pas choisi de forfait.

## Payer Procy {#pay-for-procy}

Les paiements passent par [Stripe](https://stripe.com). Procy ne voit jamais les données de votre carte.

Ouvrez **Utilisation et facturation → Facturation** dans la navigation. Vous pouvez y :

- **Ajouter un moyen de paiement** : ouvre le paiement Stripe. Une fois celui-ci terminé, votre abonnement commence.
- **Changer de forfait** : saisissez l’ID du forfait figurant dans la grille tarifaire, par exemple `team`. Le forfait et ses limites changent
  immédiatement.
- **Gérer le paiement** : ouvre le portail client de Stripe. Mettez à jour votre carte, consultez et téléchargez vos factures, ou résiliez.

Vous êtes facturé chaque mois. Le prix de base est prélevé d’avance. Les appareils supplémentaires et le dépassement d’un mois sont facturés au
début du mois suivant. Chaque mois est clôturé deux heures après sa fin, et ses quantités sont figées : l’utilisation
qui arrive plus tard apparaît sur la page Utilisation mais n’est jamais facturée.

Si vous résiliez, l’organisation passe au forfait gratuit à la fin de la période de facturation. Rien n’est supprimé.

### Plafond de dépenses {#spending-limit}

Avec un forfait qui facture le dépassement, vous pouvez définir un **Plafond de dépenses** sur la page Facturation : le
montant maximal de dépassement que vous acceptez de payer
en un mois. Une fois atteint, il agit comme un plafond de transfert (voir ci-dessous). Laissez-le vide pour ne fixer aucune limite.

## Lorsque vous atteignez le volume de transfert inclus {#when-you-reach-the-transfer-allowance}

| Où vous en êtes | Ce qui se passe |
| --- | --- |
| 80 % du volume inclus | Les administrateurs voient une bannière. Rien n’est limité. |
| 100 %, avec un forfait à dépassement | Les administrateurs voient une bannière. Le dépassement commence à être compté. Rien n’est limité. |
| Le plafond (forfait plafonné, ou plafond de dépenses atteint) | Nouveaux tunnels et envois refusés jusqu’au mois suivant. Les tunnels ouverts sont ralentis. |

Quoi qu’il arrive, **les appareils restent connectés**. Les commandes, scripts, planifications et la supervision continuent de fonctionner, et les tunnels
ouverts ne sont jamais coupés. Les limites sont remises à zéro au début de chaque mois (UTC). Pour continuer tout de suite, relevez votre plafond
de dépenses ou passez à un forfait supérieur.

## Si un paiement échoue {#if-a-payment-fails}

Stripe retente le paiement. Procy envoie un e-mail aux administrateurs et leur affiche une bannière.

1. **Les 14 premiers jours :** tout continue de fonctionner. Utilisez **Gérer le paiement** pour payer.
2. **Les 14 jours suivants :** l’organisation est en **lecture seule**. Vous pouvez vous connecter et tout voir, mais les modifications, les nouvelles
   tâches, les tunnels et les envois sont refusés, et les planifications sont suspendues. Les appareils restent connectés, et les tunnels ouverts restent actifs.
3. **Ensuite :** l’organisation peut être suspendue. Personne ne peut se connecter, et les appareils ne peuvent pas se connecter.

Le paiement de la facture en retard rétablit tout immédiatement.

## La page Utilisation {#the-usage-page}

**Utilisation et facturation → Utilisation**, dans la navigation, montre ce que votre organisation a consommé au cours d’un mois. Choisissez le mois en haut de la page. Elle est mise à jour
toutes les quelques minutes.

- **Transfert** : le transfert des tunnels et des envois, comparé à votre volume inclus.
- **Appareils facturables** : le nombre facturable jusqu’ici, avec le jour de pointe et le nombre maximal d’appareils connectés simultanément.
- **Tâches exécutées** et **Envois vers les appareils**.
- **Transfert quotidien** : le transfert par jour UTC, réparti entre données vers vous, données vers les appareils et envois.
- **Appareils au plus fort transfert** : les appareils qui ont fait transiter le plus de données ce mois-ci. Servez-vous-en pour trouver ce qui a consommé le
  volume inclus.
- **Également mesuré** : jours-appareils, heures-appareils connectées et mesures de supervision. Ces éléments ne sont pas facturés.
- **Stockage Procy**, si votre organisation l’utilise : **Stockage Procy, maximum stocké**, **Stockage Procy, téléchargé** et
  **Stockage Procy, requêtes**. Vos propres buckets ne sont pas comptés ici.

Le transfert est compté en octets de charge utile. Le surcoût du chiffrement et des protocoles n’est pas compté.
