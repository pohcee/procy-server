---
title: "Se connecter avec Google ou Microsoft (OpenID Connect, SSO)"
weight: 80
slug: oidc
source_hash: 0e0834ba8f099234cbc1e8a3bc814708c981f5924f4fad7a6811f3a94473bd6b
---
{{< toc >}}

Permettez aux utilisateurs d’un serveur auto-hébergé de se connecter avec Google, Microsoft (comptes professionnels et scolaires de Microsoft Entra ID) ou
un autre fournisseur OpenID Connect, à la place d’un mot de passe ou en plus de celui-ci. Sur [procy.sh](https://procy.sh), la connexion avec Google et Microsoft
est déjà activée. Lorsque `[oidc]` est activé, la page de connexion affiche un bouton par fournisseur, comme **Se connecter avec Google** et
**Se connecter avec Microsoft**, à côté du formulaire de mot de passe. Le serveur ne voit jamais de mot de passe Google ou Microsoft : le
fournisseur connecte l’utilisateur, et le serveur vérifie le jeton d’identité (ID token) qu’il reçoit en retour.

Un même serveur, et une même organisation, peuvent avoir des membres de tous les fournisseurs à la fois : Alice se connecte avec Google, Bob avec
Microsoft, et une même personne peut utiliser les deux pour le même identifiant.

## Comment les comptes sont associés {#how-accounts-are-matched}

Tous les fournisseurs fonctionnent de la même manière : l’adresse e-mail du compte chez le fournisseur est associée à un identifiant existant de
ce serveur, soit parce que le fournisseur garantit l’adresse, soit parce qu’un code envoyé à cette adresse la confirme.

* **Une connexion ne crée jamais de compte.** Elle connecte à un identifiant existant dont le nom d’utilisateur est l’adresse e-mail du
  compte. Les adresses sont comparées en minuscules ASCII uniquement ; une adresse contenant tout autre caractère (une lettre ressemblante
  comme le signe kelvin à la place de K) ne correspond à aucun identifiant. Les utilisateurs viennent toujours d’un administrateur, d’une invitation ou de
  l’[inscription en libre-service](/docs/self-hosting/multi-tenancy/#self-service-signup), où les comptes Google et Microsoft
  s’inscrivent de la même manière. L’ajout d’un membre n’indique jamais quel fournisseur il utilisera.
* **Le fournisseur garantit l’adresse**, chacun à sa manière :
  * **Google :** uniquement les adresses que Google gère : les comptes Gmail et Google Workspace. Un compte Google grand public
    enregistré avec une autre adresse (que son titulaire ne contrôle peut-être plus) est refusé (`unmanaged_email`), de même
    qu’un compte non vérifié (`email_unverified`). Google ne reçoit jamais de code.
  * **Microsoft :** uniquement un **membre** du locataire (tenant) du jeton (`acct` 0, et aucun `idp` désignant un autre émetteur) dont le
    locataire a vérifié le domaine de l’adresse (`xms_edov` true). Avec `tenant` défini, également l’adresse d’un membre appartenant à un
    domaine figurant dans les `allowed_domains` de ce fournisseur. Jamais l’adresse d’un invité (`acct` 1) : pour un invité, `xms_edov` indique seulement
    comment l’invité s’est connecté chez lui, et l’administrateur du locataire qui invite peut attribuer n’importe quelle adresse à un invité.
    Les comptes Microsoft personnels (outlook.com, hotmail.com) sont refusés (`personal_account`).
  * **Un autre fournisseur :** lorsque son jeton d’identité indique `email_verified`.
* **Sinon, un code confirme l’adresse.** Voir [ci-dessous](#when-the-provider-doesnt-vouch-for-the-address). Un
  compte Microsoft sans adresse e-mail saisit son adresse professionnelle, qui est ensuite confirmée de la même manière.
* **La première connexion épingle le compte du fournisseur** à l’identifiant : l’émetteur et le sujet pour Google ; le locataire
  et l’identifiant d’objet de l’utilisateur pour Microsoft (jamais l’e-mail ni l’UPN). Ensuite, l’identifiant est retrouvé grâce à cet épinglage, même si l’e-mail
  change, sans code, et un autre compte du même fournisseur qui revendique plus tard l’adresse est refusé
  (`account_mismatch`), y compris le compte de la même personne dans un autre locataire Microsoft, et même après un code. Un identifiant a
  au plus un épinglage par fournisseur, donc un compte Google et un compte Microsoft. La politique de connexion de l’organisation est vérifiée
  avant tout épinglage, si bien qu’une connexion refusée ne lie rien.
* **Une adresse ne lie un identifiant que tant que celui-ci n’a pas d’épinglage d’un autre fournisseur configuré.** Une personne qui se connecte avec
  Google puis essaie Microsoft obtient `other_provider` (« Sign in with Google, then add your Microsoft account
  under Ways to sign in in your profile »), affiché seulement une fois l’adresse garantie ou confirmée. Elle relie ce compte depuis son profil
  ([voir ci-dessous](#connect-another-provider)) ; les adresses n’ont pas besoin de correspondre.
* **Les épinglages d’un fournisseur qui n’est plus configuré ne bloquent personne, mais n’ouvrent pas non plus le compte.** Lorsque les seuls
  épinglages d’un identifiant sont ceux de fournisseurs retirés de `[oidc]` (par exemple un fournisseur générique remplacé par un autre
  émetteur), une connexion par un fournisseur configuré ne le lie par l’adresse qu’après un **code envoyé à
  l’adresse**, quel que soit le fournisseur et quoi qu’il garantisse ; la nouvelle liaison est signalée par e-mail au compte et consignée dans l’audit.
  Sans `[smtp]`, une telle connexion est refusée (`email_confirmation_unavailable`) ; la personne se connecte avec son
  mot de passe, ou un administrateur supprime les anciens épinglages (voir ci-dessous). Retirer brièvement un fournisseur ne permet donc jamais
  à un autre de s’emparer de ses comptes par le seul e-mail.
* **Une exception permet à une configuration inchangée de continuer à fonctionner :** les épinglages écrits par la version antérieure à la prise en charge de plusieurs fournisseurs
  (ils n’ont pas de groupe d’émetteur), par exemple ceux d’un émetteur remplacé à l’époque. Le **fournisseur historique** (voir ci-dessous) lie
  un tel identifiant par l’adresse sans code, comme le faisait cette version, lorsqu’il garantit l’adresse selon les règles de cette
  version (un e-mail vérifié ; pour Google, une adresse Gmail ou Workspace), et seulement lorsque **tous** les anciens épinglages de
  l’identifiant sont de ce type. La liaison est consignée dans l’audit et, lorsque le serveur peut envoyer des e-mails, signalée par e-mail au compte. Un autre
  fournisseur, ou un épinglage écrit par cette version (même d’un fournisseur retiré depuis), nécessite toujours le code.
* **L’émetteur de Google est le même avec ou sans `https://`** : les jetons d’identité de Google peuvent le nommer `accounts.google.com`, et
  les versions antérieures l’épinglaient tel que le jeton l’indiquait. Ces épinglages désignent le même compte Google.
* **Supprimer d’anciens épinglages sur un serveur qui ne peut pas envoyer d’e-mails :** un administrateur ouvre le membre sur la page **Utilisateurs**
  et supprime ses comptes de connexion, ou appelle `GET /api/v1/users/{user}/oidc-identities` pour les voir et
  `DELETE /api/v1/users/{user}/oidc-identity` (tous les épinglages ; avec `?provider=<id>`, ceux d’un fournisseur configuré). Les épinglages d’un
  fournisseur qui n’est plus configuré ne disparaissent qu’avec l’appel sans `provider`. La connexion suivante lie alors l’identifiant par
  son adresse, au moyen d’un fournisseur qui la garantit.
* Un administrateur supprime un épinglage sur la page **Utilisateurs** (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>` ;
  sans `provider`, tous les épinglages) lorsque quelqu’un change de compte ; `GET /api/v1/users/{user}/oidc-identities` les liste,
  et les membres voient les leurs avec `GET /api/v1/me/oidc-identities`. Renommer un identifiant supprime aussi les épinglages. Chaque nouvel
  épinglage est écrit dans le journal d’audit et signalé par e-mail au compte (lorsque le serveur peut envoyer des e-mails).
* **Aucun second facteur côté serveur.** Le fournisseur impose le sien (validation en deux étapes de Google, MFA ou accès conditionnel de Microsoft
  Entra), si bien qu’une authentification unique ne demande aucun code TOTP ni 2FA. Pour exiger un second facteur de chaque
  membre, imposez-le chez le fournisseur.
* Un membre de plusieurs organisations obtient le même sélecteur d’organisation qu’après un mot de passe. La session est la même
  qu’après une connexion par mot de passe (jeton, durée de vie, autorisations), et retient le fournisseur (`auth_provider` de
  `GET /api/v1/me`).

## Lorsque le fournisseur ne garantit pas l’adresse {#when-the-provider-doesnt-vouch-for-the-address}

Un compte Microsoft dont le locataire n’a pas vérifié le domaine, un invité, un compte dont le jeton n’a pas `acct` ou `xms_edov`,
ou un fournisseur générique sans `email_verified` : au lieu de refuser, le serveur envoie un code par e-mail à l’adresse et la
page le demande. Un compte Microsoft qui n’envoie pas d’adresse demande d’abord l’adresse professionnelle de la personne (`POST
/api/v1/oidc/confirm/email`) ; une adresse saisie n’est jamais considérée comme fiable avant le retour de son code.

* **C’est la boîte aux lettres qui prouve l’adresse.** Saisir le code permet au compte du fournisseur qui l’a demandé de se connecter en tant que
  titulaire de l’adresse : la page (`POST /api/v1/oidc/confirm/info`, à partir des données du serveur, jamais de l’URL) et
  l’e-mail nomment donc tous deux ce compte (son nom de connexion et son nom d’affichage tels que le fournisseur les a envoyés et, pour Microsoft, l’ID de son
  locataire) et le disent clairement. L’e-mail indique aussi l’heure, l’adresse du client et le navigateur de la demande. Une personne
  qui reçoit un code qu’elle n’a pas demandé l’ignore : rien ne change sans le code.
* Le code compte 6 chiffres, fonctionne pendant 10 minutes et pour 5 tentatives, une seule fois, et uniquement dans le navigateur qui a lancé la connexion
  (`POST /api/v1/oidc/confirm`, avec le cookie de la confirmation). Il est stocké sous forme de hachage. Une page de code valide ouverte dans
  un autre navigateur est refusée, mais n’est pas comptée comme une tentative pour le bannissement d’IP ; un code inventé l’est.
* Au plus 5 codes par heure par adresse et par compte du fournisseur, et 20 par adresse cliente (une adresse IPv6 compte
  pour son /64), y compris pour une adresse saisie. Chaque comptage et son nouveau code forment une seule étape sous verrou de base de données, si bien que des
  requêtes parallèles sur un nombre quelconque de nœuds ne dépassent jamais une limite.
* La page et l’e-mail sont identiques, que l’adresse ait un identifiant ou non ; ce n’est qu’après le bon code que la
  connexion indique « Aucun compte ne correspond … ».
* L’e-mail nomme le serveur et le compte du fournisseur qui a fait la demande (pour Microsoft, l’ID de son locataire), et demande de ne jamais
  transmettre le code.
* Avec le bon code, la connexion ou l’inscription se poursuit comme si le fournisseur avait garanti l’adresse : l’identité est épinglée, si bien que les
  connexions suivantes n’ont pas besoin de code. Lors d’une inscription, le code est une étape de cette même inscription (le nom de l’organisation est conservé).
* Chaque étape figure dans le journal d’audit (`confirmation_sent`, `confirmation_wrong_code`, `confirmation_confirmed`), et
  fonctionne sur l’ensemble des nœuds d’un cluster.
* **Le serveur doit pouvoir envoyer des e-mails :** `[smtp]`, ou l’expéditeur des inscriptions. Sans l’un des deux, ces connexions sont refusées
  avec `email_confirmation_unavailable` (ou `email_required` lorsque Microsoft n’a envoyé aucune adresse) ; les membres se connectent alors avec
  leur mot de passe.

## Relier un autre fournisseur {#connect-another-provider}

Un membre qui se connecte avec un fournisseur en ajoute un autre dans son **Profil**, sous **Moyens de connexion** (**Ajouter un
compte Microsoft**). Chaque compte qui y est listé ouvre le même utilisateur, et la ligne de celui utilisé pour la session en cours
l’indique. Cela ne fonctionne que
depuis une session ouverte **sur le site web** : une session issue d’une connexion par mot de passe (avec son second facteur, lorsqu’il
est exigé) ou d’une connexion par un fournisseur sur le site web, ou issue d’une telle session par un changement d’organisation. Jamais une
session `procy login` (même approuvée par une session du site web), un jeton d’API ou une session antérieure à cette version.
La session doit dater de moins de 15 minutes (sinon `reauth_required` ; reconnectez-vous), et cela ne vaut que pour cette
session **et ce navigateur** :

1. `POST /api/v1/me/oidc-connect {provider}` définit un cookie qui lie la connexion à ce navigateur et renvoie
   l’adresse vers laquelle le navigateur se rend (`GET /api/v1/oidc/login?connect=…`, valable une fois pendant 2 minutes et uniquement avec le
   cookie : dans tout autre navigateur, elle ne fait rien).
2. Le fournisseur connecte la personne et renvoie le navigateur vers l’interface web avec un code de liaison.
3. L’interface web affiche le compte du fournisseur fourni par le serveur (`POST /api/v1/me/oidc-connect/pending {code}`) et
   l’identifiant qu’il ouvrira, et demande **Ajouter ce moyen de connexion ?** ; elle ne relie jamais rien d’elle-même. Lorsque l’adresse du compte
   n’est pas l’identifiant, la personne confirme d’abord que les deux adresses sont bien les siennes.
4. Au clic, `POST /api/v1/me/oidc-connect/finish {code}` épingle ce compte.

Une liaison lancée par une autre session, un autre compte ou un autre navigateur est refusée (`connect_mismatch`), si bien qu’un lien envoyé par quelqu’un
d’autre ne peut pas attacher son compte au vôtre. L’adresse du compte du fournisseur n’a pas besoin d’être celle de l’identifiant. Le compte reçoit
un e-mail à ce sujet, et le journal d’audit une entrée (`connected`). Le journal d’accès (`access_log_file`) omet les
valeurs à usage unique de ces adresses (`connect`, ainsi que le `code` et le `state` du fournisseur).

## Qui peut se connecter et comment {#who-may-sign-in-how}

Sur un serveur autonome (SQLite), chaque utilisateur peut utiliser à la fois un mot de passe et l’authentification unique. Sur un serveur avec
`[storage] backend = "postgres"`, chaque membre se connecte avec un **mot de passe**, avec l’**authentification unique** (n’importe quel fournisseur de
`[oidc]`), ou **les deux** (par défaut). Ce paramètre ne nomme jamais de fournisseur :

* **Les opérateurs de la plateforme** (membres de `_system`) se connectent uniquement par authentification unique, et uniquement par les fournisseurs ayant
  `operators = true` (défini sur chaque fournisseur de la liste ; voir [ci-dessous](#configure-the-server)) ; un autre fournisseur reçoit
  `operator_provider`. Une connexion par mot de passe est refusée même si le compte a un mot de passe, et
  `rportd org add-admin _system <email>` crée des opérateurs sans mot de passe.
* **Une organisation peut exiger l’authentification unique.** Ses administrateurs l’activent avec l’interrupteur **Exiger la connexion avec …**
  de la page **Organisation** (API : `PUT /api/v1/organization/sign-in` ; opérateurs :
  `PUT /api/v1/operator/organizations/{id}/sign-in`). Les connexions par mot de passe reçoivent alors 403 `oidc_required`, les sessions par mot de passe
  se terminent à leur requête suivante (sur les autres nœuds, en 15 secondes), et les nouveaux membres sont créés sans mot de passe.
  Les membres continuent de se connecter avec le fournisseur qu’ils utilisent. Un administrateur ne peut l’activer que s’il est connecté par
  authentification unique (n’importe quel fournisseur), si bien qu’il ne peut pas s’enfermer dehors.
* **Par membre.** Un administrateur définit la méthode d’un membre sur la page **Utilisateurs** (API : `sign_in` dans
  `POST /api/v1/users` et `PUT /api/v1/users/{user}`). Les membres modifient la leur dans leur profil
  (`PUT /api/v1/me/sign-in`) ; « SSO uniquement » nécessite d’abord une authentification unique liée. Les valeurs stockées restent `both`,
  `password`, `oidc` et `service`.
* **Les jetons d’API** ne sont pas des mots de passe : ils continuent de fonctionner.
* **`procy login`** (la CLI) est approuvé dans l’interface web et se connecte de la même manière que la session qui l’a approuvé, fournisseur compris.
* **Les comptes de service** servent à l’automatisation (CI, scripts) dans les organisations qui exigent l’authentification unique : ils ne se connectent
  jamais, et n’ont donc besoin ni d’un compte chez un fournisseur ni d’un identifiant de type adresse e-mail. Voir
  [comptes de service](/docs/api-and-cli/api-authentication/#service-accounts).

La politique ne s’applique que tant que `[oidc]` est activé, si bien qu’une panne d’un fournisseur ou une erreur de configuration peut être corrigée en
désactivant `[oidc]`. Les comptes créés sans mot de passe ne peuvent toujours pas se connecter avec un mot de passe : un mot de passe vide ne
correspond jamais.

## Créer le client OAuth Google {#create-the-google-oauth-client}

1. Dans la [console Google Cloud](https://console.cloud.google.com/), choisissez un projet, ouvrez **APIs & Services → OAuth
   consent screen** et configurez-le : type d’utilisateur **External** (ou **Internal** pour n’autoriser que votre Workspace), le nom
   de l’application, une adresse e-mail d’assistance, et uniquement les scopes `openid`, `email` et `profile`.
2. Ouvrez **APIs & Services → Credentials → Create credentials → OAuth client ID**, type d’application **Web
   application**.
3. Sous **Authorized redirect URIs**, ajoutez exactement le callback du serveur : `https://<api domain>/api/v1/oidc/callback`.
   Google n’accepte pas de caractères génériques : chaque domaine sous lequel l’API est atteinte a besoin de sa propre entrée.
4. Enregistrez, puis copiez l’ID et le secret du client. Stockez le secret dans un fichier que seul l’utilisateur sous lequel tourne `rportd` peut lire, par
   exemple `/etc/rport/oidc-client-secret` avec le mode `0640`, le propriétaire `root` et le groupe `rport`.

## Créer l’application Microsoft {#create-the-microsoft-app}

La connexion avec Microsoft accepte les comptes professionnels et scolaires de n’importe quel locataire Microsoft Entra ID (organisations Microsoft 365), ou
d’un seul locataire. Il vous faut un compte autorisé à inscrire des applications dans un locataire qui vous appartient ; n’importe quel locataire convient, y compris
un locataire gratuit.

1. Ouvrez le [centre d’administration Microsoft Entra](https://entra.microsoft.com/), puis **Entra ID → App registrations → New
   registration**.
2. Nommez-la (les utilisateurs voient ce nom lorsqu’ils donnent leur consentement). Sous **Supported account types**, choisissez **Accounts in any
   organizational directory (Any Microsoft Entra ID tenant - Multitenant)**. Pour un serveur destiné à une seule entreprise, choisissez
   **Accounts in this organizational directory only (Single tenant)** et définissez `tenant` (voir ci-dessous).
3. Sous **Redirect URI**, choisissez la plateforme **Web** et saisissez exactement le callback du serveur :
   `https://<api domain>/api/v1/oidc/callback`. Inscrivez l’application.
4. Dans **Overview**, copiez l’**Application (client) ID** et, pour un seul locataire, le **Directory (tenant) ID**.
5. Ajoutez les revendications (claims) facultatives du jeton **ID** (tableau ci-dessous). Acceptez l’activation de l’autorisation Microsoft Graph `email`
   lorsqu’elle vous est proposée.
6. **API permissions** n’a besoin que des autorisations déléguées Microsoft Graph `openid`, `email` et `profile` (l’autorisation
   `User.Read` par défaut peut rester).
7. Ouvrez **Certificates & secrets → Client secrets → New client secret**, et copiez sa **Value** (pas l’ID du secret)
   dans un fichier que seul l’utilisateur sous lequel tourne `rportd` peut lire, par exemple `/etc/rport/oidc-microsoft-secret` avec le mode
   `0640`, le propriétaire `root` et le groupe `rport`. Les secrets expirent (au plus tard au bout de 24 mois) : notez la date et remplacez le fichier
   avant cette échéance.

**Revendications facultatives.** En décembre 2026 :

| Revendication | Son rôle ici | Comment l’ajouter | Sans elle |
| --- | --- | --- | --- |
| `email` | l’adresse associée | **Token configuration → Add optional claim**, type **ID** | la personne saisit son adresse et la confirme avec un code |
| `acct` | distingue les membres (0) des invités (1) | de la même manière | chaque première connexion nécessite un code |
| `xms_edov` | le domaine est vérifié | dans **Manifest** (voir ci-dessous) | chaque première connexion nécessite un code, sauf si `tenant` et `allowed_domains` garantissent l’adresse |
| `idp` | nomme l’émetteur d’origine d’un invité | rien : Microsoft l’envoie lorsqu’il diffère de l’émetteur | — |

Le portail ne liste plus `xms_edov` : ouvrez **Manifest** et ajoutez `{"name": "xms_edov", "essential": false}` à
`optionalClaims.idToken`. Le portail peut avertir qu’il ne s’agit pas d’une revendication facultative valide ; elle est tout de même envoyée.

Le serveur n’utilise pas `upn`, `preferred_username`, `verified_primary_email` ni `verified_secondary_email`. N’activez jamais
**`acceptMappedClaims`** dans le manifeste, et n’attribuez pas de stratégie de mappage de revendications (claims-mapping policy) à l’application : l’un comme l’autre permet à un
administrateur de locataire de réécrire des revendications comme `email` dans les jetons auxquels ce serveur fait confiance.

**Approbation par chaque organisation.** De nombreux locataires ne permettent pas à leurs utilisateurs de consentir aux applications d’un éditeur non vérifié : leur
première connexion se termine donc par `admin_consent_required`. La page montre alors à l’administrateur du locataire un lien,
`https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`, qui l’envoie chez Microsoft pour approuver l’application
pour toute son organisation, puis le ramène à la page de connexion (avec `&signup=1`, à la page d’inscription, où la
personne termine plus tard son inscription avec le nom d’organisation qu’elle a saisi). Vous faire vérifier en tant qu’éditeur (**Branding &
properties → Publisher verification**, qui nécessite un ID Microsoft AI Cloud Partner Program) rend l’approbation plus rare, mais
c’est facultatif.

Un cloud national utilise sa propre autorité comme `issuer`, par exemple `https://login.microsoftonline.us/organizations/v2.0`.

## Configurer le serveur {#configure-the-server}

Listez une table `[[oidc.providers]]` par fournisseur. L’ordre est celui des boutons.

```toml
[oidc]
  enabled = true
  ## L'URI de redirection enregistrée auprès de chaque fournisseur.
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  ## L'interface web vers laquelle revient une connexion (sa page /auth/oidc). Par défaut : le schéma et l'hôte de redirect_url.
  #ui_url = "https://procy.example.com"

[[oidc.providers]]
  ## Un ID court : lettres minuscules, chiffres et « - ». Il est stocké avec chaque épinglage et chaque session : ne le changez pas.
  id = "google"
  ## google, microsoft ou generic
  type = "google"
  client_id = "1234-abc.apps.googleusercontent.com"
  ## Le secret du client est lu uniquement depuis ce fichier, jamais depuis la configuration elle-même.
  client_secret_file = "/etc/rport/oidc-client-secret"
  ## Uniquement ces domaines Google Workspace (revendication hd).
  #allowed_domains = ["example.com"]
  ## Les opérateurs de la plateforme peuvent se connecter par ce fournisseur : obligatoire, et true pour au moins un fournisseur.
  operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Par défaut : comptes professionnels et scolaires de n'importe quel locataire.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## Une seule entreprise : son Directory (tenant) ID.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Uniquement ces domaines de messagerie. Avec tenant, l'adresse d'un membre dans l'un d'eux compte comme garantie.
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Microsoft"
  operators = true

#[[oidc.providers]]
#  id = "okta"
#  type = "generic"
#  issuer = "https://example.okta.com"
#  client_id = "…"
#  client_secret_file = "/etc/rport/oidc-okta-secret"
#  button_label = "Sign in with Okta"
#  operators = false
```

* **`tenant`** (Microsoft uniquement) n’admet qu’un seul locataire : tout autre reçoit `wrong_tenant`, vérifié à la fois par rapport à la revendication `tid`
  et à l’émetteur. Les adresses de ses membres appartenant à un domaine de `allowed_domains` comptent alors comme garanties sans
  `xms_edov`, car l’annuaire de cette entreprise les garantit lui-même. Les autres adresses, les invités (comptes invités depuis
  l’extérieur) et tout le monde lorsque la revendication `acct` est absente nécessitent `xms_edov` ou un code.
* **`operators`** doit être défini sur chaque entrée `[[oidc.providers]]` et valoir true pour au moins l’une d’elles, sinon le serveur
  ne démarre pas. Le journal de démarrage liste les fournisseurs que les opérateurs peuvent utiliser. L’ancienne forme à un seul fournisseur autorise
  les opérateurs, comme auparavant.
* **Le fournisseur historique** est celui qu’utilisaient les versions antérieures, qui n’avaient qu’un seul fournisseur : leurs sessions, connexions
  en attente et approbations `procy login` n’enregistrent pas de fournisseur et comptent comme les siennes, et ses sessions et codes de connexion
  gardent les formes que ces versions acceptent. Il est fixe, jamais déterminé par sa position en tête de liste : le fournisseur de la
  forme à un seul fournisseur, sinon celui qui a `legacy = true` (au plus un), sinon le fournisseur de type `google`. Marquez votre
  ancien fournisseur `legacy = true` lorsque ce n’est pas Google. Sans fournisseur historique, les sessions qui n’en nomment aucun se terminent, chaque
  session a la forme plus récente, et les identifiants que seules les versions antérieures ont épinglés nécessitent un code envoyé par e-mail ; le serveur consigne un
  avertissement au démarrage. Réordonner la liste ne change rien.
* Il peut y avoir un seul fournisseur `microsoft` ; un fournisseur générique ne peut pas utiliser l’émetteur de Google.

L’ancienne forme à un seul fournisseur fonctionne toujours et équivaut à un seul fournisseur (ID `google` lorsque `issuer` est celui de Google ou
n’est pas défini, sinon ID `oidc` de type generic) :

```toml
[oidc]
  enabled = true
  #issuer = "https://accounts.google.com"
  client_id = "1234-abc.apps.googleusercontent.com"
  client_secret_file = "/etc/rport/oidc-client-secret"
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Google"
```

Pour y ajouter Microsoft, déplacez `issuer`, `client_id`, `client_secret_file`, `allowed_domains` et `button_label` dans
un `[[oidc.providers]]` avec `id = "google"` (ou `id = "oidc"`, `type = "generic"` et `legacy = true` pour un autre
émetteur), afin que les épinglages et sessions existants gardent leur fournisseur. Mélanger les deux formes est une erreur.

Le serveur lit les fichiers de secret au démarrage et refuse de démarrer si l’un d’eux est absent ou vide. Le document de découverte et les clés
d’un fournisseur sont récupérés lors de sa première connexion, si bien que le serveur démarre même lorsqu’un fournisseur est injoignable.
`redirect_url` et les émetteurs doivent être en `https` (`http` simple uniquement pour `localhost` et les adresses de bouclage).

Dans un [cluster](/docs/self-hosting/postgres/#run-several-nodes), donnez à chaque processus d’API les mêmes paramètres `[oidc]`. Une
connexion peut commencer sur un nœud et revenir sur un autre : les connexions en attente et les codes sont conservés dans la base de données. Retirer
un fournisseur de `[oidc]` arrête ses sessions à partir de leur requête suivante : elles sont refusées tant que le fournisseur n’est pas
configuré. Si vous le configurez de nouveau avec le même ID avant leur expiration, elles fonctionnent à nouveau. Pour y mettre fin définitivement, supprimez
les sessions des personnes concernées (`DELETE /api/v1/users/{user_id}/sessions`).

### Mettre à niveau et revenir en arrière sur un cluster {#upgrading-and-rolling-back-a-cluster}

Pour ajouter un fournisseur, mettez d’abord à niveau chaque nœud vers une version qui connaît `[[oidc.providers]]`, puis l’interface web, et seulement
ensuite modifiez la configuration : un nœud plus ancien ne sait pas lire la nouvelle forme. Tant que des nœuds des deux versions tournent, les plus anciens
refusent ce que seuls les plus récents doivent prendre :

* une session de tout fournisseur autre que le fournisseur historique est signée en HS384, et les nœuds plus anciens n’acceptent que HS256 : ils répondent
  401, et l’interface web se reconnecte sur le nœud qu’elle atteint ;
* son code de connexion est recherché sous une forme que les nœuds plus anciens ne trouvent pas, si bien qu’ils ne peuvent pas le transformer en session de leur unique
  fournisseur ;
* une connexion en attente d’un autre fournisseur qui revient sur un nœud plus ancien échoue à ses vérifications (le mauvais fournisseur
  échange le code).

* en https, le cookie de connexion est désormais `__Host-procy_oidc` (défini par cet hôte uniquement, chemin `/`), là où les versions antérieures
  utilisaient `procy_oidc`. Une connexion commencée sur un nœud plus ancien se termine quand même sur un nœud plus récent, qui accepte l’ancien cookie
  uniquement pour cela : une connexion en attente ou un code de connexion écrits par un nœud plus ancien (ils ne nomment aucun fournisseur), jamais ceux qu’un
  nœud plus récent a écrits, ni une confirmation ni une liaison. Une connexion commencée sur un nœud plus récent et terminée sur un plus ancien échoue
  avec « started in another browser », et la personne se reconnecte. L’ancien cookie pourra être abandonné dans la version
  qui suivra celle-ci, une fois que tous les nœuds exécuteront celle-ci.

Les sessions du fournisseur historique, les sessions par mot de passe et les jetons d’API fonctionnent sur tous les nœuds. **Notes de mise à niveau :**

* Les épinglages d’un fournisseur que vous retirez ne bloquent plus les autres fournisseurs ; ces comptes ne se lient par e-mail qu’après un code
  envoyé par e-mail, sauf les épinglages écrits par les versions antérieures, que le fournisseur historique lie toujours par e-mail comme avant (voir
  [Comment les comptes sont associés](#how-accounts-are-matched)). Sans `[smtp]`, supprimez les anciens épinglages comme décrit dans cette section.
* Avec la forme en liste, gardez un fournisseur historique (`legacy = true` sur votre ancien fournisseur, sauf si c’est Google). Le
  serveur consigne un avertissement au démarrage lorsqu’il n’y en a pas.
* Une connexion, une confirmation et une liaison ont chacune leur propre cookie (`procy_oidc`, `procy_oidc_confirm`,
  `procy_oidc_connect`, en https avec `__Host-`), conservé par navigateur, si bien qu’un second onglet ne perturbe pas le premier.

Pour revenir en arrière :

1. Remettez la configuration à un seul fournisseur (ou une liste ne contenant que le fournisseur historique) sur chaque nœud et redémarrez-les :
   les sessions des autres fournisseurs se terminent à leur requête suivante.
2. Installez la version antérieure. Elle refuse toute session restante d’un autre fournisseur (HS384) ; ces personnes se reconnectent
   avec le fournisseur historique ou leur mot de passe.
3. Les épinglages, codes et liaisons restent dans la base de données pour la prochaine mise à niveau ; la version antérieure les ignore.

## Déroulement d’une connexion {#how-a-sign-in-works}

1. Le bouton envoie le navigateur vers `GET /api/v1/oidc/login?provider=<id>` (sans `provider`, comme l’envoient les interfaces web antérieures :
   le premier fournisseur de la liste). Le serveur stocke une connexion en attente (fournisseur, state aléatoire, nonce et
   vérificateur PKCE ; valable 10 minutes, à usage unique), la lie à ce navigateur avec un cookie (en https
   `__Host-procy_oidc`, qu’aucun autre hôte, pas même un sous-domaine voisin, ne peut définir ni masquer ; une requête comportant deux de ces
   cookies est refusée), et redirige vers le fournisseur. Le navigateur conserve une seule valeur de ce type pour toutes ses connexions (une
   confirmation et une liaison ont leur propre cookie), si bien qu’une connexion dans un second onglet ne perturbe pas la première.
2. Le fournisseur renvoie le navigateur vers `GET /api/v1/oidc/callback`. Le serveur vérifie le cookie, échange le code
   avec le vérificateur PKCE du fournisseur avec lequel la connexion a commencé (jamais celui que nomme la requête), et vérifie le jeton
   d’identité : signature, émetteur (pour Microsoft, l’émetteur du propre locataire du jeton), audience (l’ID du client), expiration
   et nonce. L’e-mail doit être vérifié comme décrit plus haut, et `allowed_domains` s’applique.
3. Lorsque le fournisseur ne garantit pas l’adresse, le serveur envoie un code par e-mail et la page le demande (voir plus haut).
   Sinon, et après le bon code, le serveur vérifie la politique de connexion, épingle le compte et redirige vers la
   page `/auth/oidc` de l’interface avec un code de connexion à usage unique dans le fragment de l’URL (valable 5 minutes), ou avec une
   erreur. La page échange le code contre une session auprès de `POST /api/v1/oidc/token`. Seul le navigateur
   qui a lancé la connexion peut le faire (le cookie l’accompagne), si bien que personne ne peut connecter quelqu’un d’autre à son propre
   compte au moyen d’un lien.

**Ne servez pas d’autres pages web sous ce nom d’hôte.** Les cookies ne distinguent pas les ports : une page servie sous le propre nom d’hôte
du serveur sur un autre port, comme la page web d’un appareil à travers un tunnel, reçoit les cookies de liaison et peut définir les siens.
Avec l’un d’eux, elle pourrait connecter un visiteur au propre compte du propriétaire de la page (login CSRF) ; elle ne peut pas détourner une connexion ou une
liaison, qui nécessitent aussi les valeurs à usage unique que seules les pages du serveur lui-même voient. Donnez aux tunnels un autre nom d’hôte
(`[server] tunnel_host`).

Les échecs d’authentification unique ne comptent pas pour les bannissements liés aux tentatives de mot de passe ; seuls les codes de connexion inventés auprès de
`POST /api/v1/oidc/token` comptent contre l’adresse IP. Chaque connexion, réussie ou non, est écrite dans le journal
d’audit (application `auth.oidc`, avec l’ID du fournisseur) ; les échecs qui n’appartiennent à aucune organisation vont dans le journal d’audit des opérateurs
de la plateforme.

## Gérer les opérateurs {#managing-operators}

```shell
# ajouter un opérateur de la plateforme : pas de mot de passe ; il se connecte par un fournisseur des opérateurs en tant que ops@example.com
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
# en retirer un (sessions et jetons d'API prennent fin ; le dernier reste, sauf avec --force)
rportd org remove-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Les opérateurs peuvent aussi ajouter et retirer des opérateurs sur la page **Opérateurs** du site web, avec un compte Google comme avec un compte
Microsoft. Quelle que soit la méthode, les autres opérateurs (et celui qui est retiré) en sont informés par e-mail, avec le nom de l’auteur et
la façon d’annuler ; une modification faite en ligne de commande est signalée par e-mail à tous les opérateurs. Le changement de nom de l’identifiant d’un opérateur est aussi signalé
par e-mail, aux deux adresses : le changement de nom dissocie son compte Google ou Microsoft, et la personne qui détient la nouvelle adresse lie
le sien à la première connexion. Voir [les opérateurs sont informés des nouveaux
opérateurs](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Voir [organisations](/docs/self-hosting/multi-tenancy/) pour tout ce que font par ailleurs les opérateurs.
