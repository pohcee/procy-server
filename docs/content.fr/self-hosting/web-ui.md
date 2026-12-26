---
title: "Interface web"
weight: 20
slug: web-ui
source_hash: 8f5d0504f0acbb5357c22700ef98deac7c7d121f53070c34de411f70c0c47650
---
{{< toc >}}

Installez l’interface web de Procy sur votre propre serveur. Cette page concerne uniquement l’auto-hébergement : sur [procy.sh](https://procy.sh), l’interface est déjà en place.

L’interface est un ensemble de fichiers HTML, JavaScript et ressources statiques, publié séparément du serveur. `rportd` la sert depuis son `doc_root` sur l’adresse de l’API ; l’interface et l’API partagent donc une même URL et n’ont besoin d’aucun autre serveur web. Comme le serveur, elle est open source sous licence AGPL-3.0 : le code se trouve dans le [dépôt procy-ui](https://github.com/pohcee/procy-ui).

## Installation {#install-it}

1. Dans la section `[api]` de `rportd.conf`, écoutez sur une adresse que votre navigateur peut atteindre et définissez la racine des documents :

   ```text
   [api]
     address = "0.0.0.0:3000"
     doc_root = "/var/lib/rport/docroot"
   ```

2. Téléchargez le dernier `procy-ui-<version>.zip` depuis les [versions de l’interface](https://github.com/pohcee/procy-ui/releases/latest) et décompressez-le dans la racine des documents :

   ```shell
   sudo mkdir -p /var/lib/rport/docroot
   cd /var/lib/rport/docroot
   UI_TAG=$(curl -fsSL https://api.github.com/repos/pohcee/procy-ui/releases/latest \
     | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
   sudo curl -fsSL -o procy-ui.zip \
     "https://github.com/pohcee/procy-ui/releases/download/${UI_TAG}/procy-ui-${UI_TAG#v}.zip"
   sudo unzip -qq procy-ui.zip && sudo rm -f procy-ui.zip
   cd ~
   sudo chown -R rport:rport /var/lib/rport/docroot
   ```

3. Redémarrez `rportd`, ouvrez l’URL de l’API dans un navigateur et connectez-vous avec un [utilisateur de l’API](/docs/api-and-cli/api-authentication/).

{{< hint type=caution >}}
Le serveur est généralement exposé à Internet. Ne servez jamais l’API et l’interface en HTTP simple : [activez d’abord HTTPS](/docs/self-hosting/securing-rportd-with-https/).
{{< /hint >}}

## Mise à jour {#update-it}

Décompressez une version plus récente par-dessus la racine des documents de la même manière ; aucun redémarrage n’est nécessaire. Supprimez d’abord les anciens fichiers si vous voulez une copie propre. Gardez l’interface et le serveur sur des versions correspondantes : une nouvelle interface peut appeler des routes d’API qu’un serveur plus ancien ne possède pas.

## Ce qui s’affiche {#what-shows-up}

L’interface demande au serveur ce qu’il prend en charge (`GET /api/v1/status`) et n’affiche que les pages correspondantes. Un serveur autonome sur SQLite affiche les appareils, les tunnels, les commandes, les scripts, les planifications, la bibliothèque, le coffre-fort, les utilisateurs et le journal d’audit. Un serveur sur [Postgres](/docs/self-hosting/postgres/) peut aussi afficher les organisations, les membres et invitations, l’utilisation, la facturation et la console d’exploitation, selon ce que vous activez. Avec [Se connecter avec Google ou Microsoft](/docs/self-hosting/oidc/), la page de connexion affiche un bouton par fournisseur à côté du formulaire de mot de passe.

## Statistiques d’audience (désactivées par défaut) {#analytics-off-by-default}

L’interface n’envoie rien à des tiers, sauf si vous l’activez. Pour mesurer les visites des pages publiques avec votre propre conteneur [Google Tag Manager](https://tagmanager.google.com/), définissez son ID dans la section `[api]` :

```text
[api]
  gtm_container_id = "GTM-XXXXXXX"
```

Lorsqu’il est défini, et seulement dans ce cas :

* Tag Manager ne se charge que sur les pages publiques, tant que personne n’est connecté : la page d’accueil, la page de connexion (et sa page de retour Google) et les pages d’inscription. Les pages accessibles après connexion ne le chargent jamais. Quitter une page qui l’a chargé pour une page accessible après connexion (en se connectant, par exemple) entraîne un rechargement complet de la page ; rien n’est donc envoyé depuis l’application.
* Les pages vues ne transmettent que le chemin de la page, jamais sa chaîne de requête ni son fragment, où transitent les codes de connexion et les jetons des liens envoyés par e-mail. Une page ouverte avec une chaîne de requête ou un fragment, comme un lien reçu par e-mail, ne charge pas Tag Manager. Seule exception : la page sur laquelle se termine une inscription. Une fois le jeton ou l’adresse e-mail retiré de la barre d’adresse et l’inscription réussie, elle charge Tag Manager pour envoyer `procy_sign_up`, uniquement si le visiteur avait déjà accepté.
* Le [Consent Mode v2](https://developers.google.com/tag-platform/security/guides/consent) refuse par défaut tout stockage (`ad_storage`, `ad_user_data`, `ad_personalization`, `analytics_storage`) avant le chargement du conteneur. Un bandeau demande l’accord pour les cookies de mesure d’audience : *Accepter* n’accorde que `analytics_storage`, le consentement publicitaire reste refusé. Le navigateur conserve le choix pendant 12 mois, et *Paramètres des cookies*, dans le pied de page, permet de le modifier.
* `rportd` n’envoie pas de Content-Security-Policy ; il n’y en a donc aucune à modifier. Si votre proxy inverse en ajoute une, autorisez `https://www.googletagmanager.com` (script, img, connect) ainsi que `https://*.google-analytics.com` et `https://*.analytics.google.com` (connect, img) sur les pages de l’interface.

Les balises elles-mêmes, comme une balise Google Analytics 4 qui nécessite `analytics_storage`, sont configurées dans le conteneur Tag Manager. À chaque page publique vue, y compris la première, l’interface envoie à `dataLayer` un événement `procy_page_view` avec `page_path`, `page_location` et `page_title`.

Deux autres événements sont prévus comme événements clés. Ils ne sont envoyés qu’après *Accepter*, avec les trois mêmes champs de page :

* `procy_sign_up` : une inscription a abouti, même si elle attend une approbation. `method` vaut `google`, `microsoft`, `generic` (un autre fournisseur) ou `email`. Il n’indique jamais qui s’est inscrit.
* `procy_generate_lead` : un clic sur l’adresse de contact sous les offres de la page d’accueil. `lead_type` vaut `sales`.
