---
title: "Bien démarrer sur procy.sh"
weight: 10
slug: getting-started
source_hash: d55d6808fbcfa38dc04c19e1ee9648648cbf59bcbb035b64f40d0108bb19d713
---
{{< toc >}}

Cette page vous mène de zéro à un premier appareil connecté sur Procy hébergé, à l’adresse [procy.sh](https://procy.sh) : inscription,
attente de la vérification de votre organisation, ajout d’un appareil et invitation de votre équipe. Si vous exploitez votre propre serveur, commencez plutôt par
le [démarrage rapide en auto-hébergement](/docs/self-hosting/quick-start/).

{{< hint type=note title="Aperçu" >}}
Procy hébergé est en préversion. Les fonctionnalités et les forfaits peuvent changer.
{{< /hint >}}

## 1. Inscrivez-vous {#1-sign-up}

1. Ouvrez [procy.sh](https://procy.sh) et choisissez **Essayer gratuitement**.
2. Saisissez le **Nom de l’organisation**. C’est généralement le nom de votre entreprise ou de votre équipe.
3. Choisissez **Continuer avec Google** ou **Continuer avec Microsoft**. Le fournisseur confirme votre adresse e-mail, si bien
   qu’en général aucun e-mail de confirmation n’est envoyé. Google fonctionne avec les adresses Gmail et Google Workspace, Microsoft avec les comptes
   professionnels ou scolaires.

Vous devenez le premier administrateur de l’organisation. Chaque organisation commence par un essai gratuit, et aucun moyen de paiement
n’est nécessaire pour démarrer. Consultez [Facturation et utilisation](/docs/hosted/billing-and-usage/) pour savoir ce qui se passe à la fin de
l’essai.

{{< hint type=note >}}
Les nouvelles organisations [exigent l’authentification unique](/docs/hosted/organizations/#require-single-sign-on) : les membres se connectent
avec Google ou Microsoft, et aucun d’entre eux n’a de mot de passe Procy.

Avec Microsoft :

- Les comptes Microsoft personnels (comme les adresses outlook.com ou hotmail.com) ne peuvent pas être utilisés.
- L’administrateur Microsoft de votre organisation devra peut-être d’abord approuver Procy. La page affiche alors un lien à lui
  envoyer.
- Si Microsoft ne garantit pas votre adresse, Procy vous envoie un code par e-mail pour la confirmer.
{{< /hint >}}

## 2. Attendez la vérification {#2-wait-for-the-review}

Une personne vérifie chaque nouvelle organisation avant son ouverture. Cela protège le service contre les abus. Nous vous envoyons un e-mail lorsque votre
organisation est prête. D’ici là, vous ne pouvez pas vous y connecter.

Lorsque l’e-mail arrive, allez sur [procy.sh](https://procy.sh), choisissez **Se connecter** et connectez-vous de la même manière que lors de votre inscription.

## 3. Ajoutez votre premier appareil {#3-add-your-first-device}

Avant de commencer, vérifiez que l’appareil peut joindre Procy. Tout passe par des connexions sortantes, mais les pare-feu et proxys stricts
peuvent nécessiter les règles décrites dans [Exigences réseau](/docs/hosted/network-requirements/).

1. Dans l’interface web, ouvrez **Appareils** et choisissez **Ajouter un appareil**.
2. Conservez l’ID et le mot de passe générés, ou saisissez un ID qui vous parle, puis confirmez.
3. La boîte de dialogue **Installer le client** s’ouvre. Gardez l’URL de connexion `https://connect.procy.sh` et choisissez les options
   d’installation souhaitées. Voir [Options du programme d’installation](/docs/devices/install-and-run-a-client/#installer-options).
4. Copiez la commande Linux ou Windows et exécutez-la sur l’appareil : sous Linux en tant que root, et sous Windows dans PowerShell en tant
   qu’administrateur.

Au bout de quelques secondes, l’appareil apparaît sur la page **Appareils**. Sélectionnez-le pour voir ses détails, exécuter une commande ou
ouvrir un tunnel.

La commande d’installation contient un code à usage unique qui expire au bout d’une heure. S’il a expiré, ouvrez **Paramètres → Identifiants d’appareil**,
trouvez l’ID de l’appareil et choisissez **Installer le client** dans son menu d’actions pour obtenir une nouvelle commande. Pour macOS et les autres systèmes que le programme d’installation
ne prend pas en charge, voir [Installer et exécuter un client Procy](/docs/devices/install-and-run-a-client/).

## 4. Invitez votre équipe {#4-invite-your-team}

1. Ouvrez **Paramètres → Utilisateurs** et choisissez **Inviter un membre**.
2. Saisissez l’adresse e-mail de la personne et choisissez ses [groupes d’utilisateurs](/docs/hosted/permissions-model/). Les membres
   d’**Administrateurs** peuvent tout faire. Donnez aux autres personnes un groupe qui n’accorde que ce dont elles ont besoin.
3. Dites-leur de se connecter sur [procy.sh](https://procy.sh).

Une personne qui a déjà un compte Procy reçoit une invitation à accepter après s’être connectée. Une adresse encore inconnue obtient
immédiatement un compte. Voir [Organisations et membres](/docs/hosted/organizations/) pour les détails.

## Étapes suivantes {#next-steps}

- Regroupez vos appareils et contrôlez qui peut y accéder : [Qui peut accéder à un appareil](/docs/devices/who-can-reach-a-device/),
  les [groupes d’appareils](/docs/devices/client-groups/) et le [modèle d’autorisations](/docs/hosted/permissions-model/).
- Accédez à SSH, au bureau à distance ou à une page web sur un appareil : [Gérer les tunnels](/docs/remote-access/managing-tunnels/).
- Exécutez une commande sur de nombreux appareils à la fois : [Exécution de commandes](/docs/automation/command-execution/).
- Automatisez Procy depuis des scripts : [Authentification à l’API](/docs/api-and-cli/api-authentication/).
