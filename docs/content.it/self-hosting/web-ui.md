---
title: "Interfaccia web"
weight: 20
slug: web-ui
source_hash: 8f5d0504f0acbb5357c22700ef98deac7c7d121f53070c34de411f70c0c47650
---
{{< toc >}}

Installa l’interfaccia web di Procy sul tuo server. Questa pagina riguarda solo il self-hosting: su [procy.sh](https://procy.sh) l’interfaccia è già disponibile.

L’interfaccia è un pacchetto di file HTML, JavaScript e risorse statiche, rilasciato separatamente dal server. `rportd` la serve dalla propria `doc_root` sull’indirizzo dell’API, quindi l’interfaccia e l’API condividono un unico URL e non serve un altro server web. Come il server, è open source sotto licenza AGPL-3.0: il codice si trova nel [repository procy-ui](https://github.com/pohcee/procy-ui).

## Installarla {#install-it}

1. Nella sezione `[api]` di `rportd.conf`, metti in ascolto il server su un indirizzo raggiungibile dal tuo browser e imposta la doc root:

   ```text
   [api]
     address = "0.0.0.0:3000"
     doc_root = "/var/lib/rport/docroot"
   ```

2. Scarica il `procy-ui-<version>.zip` più recente dalle [release dell’interfaccia](https://github.com/pohcee/procy-ui/releases/latest) ed estrailo nella doc root:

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

3. Riavvia `rportd`, apri l’URL dell’API in un browser e accedi con un [utente dell’API](/docs/api-and-cli/api-authentication/).

{{< hint type=caution >}}
Di solito il server è esposto a internet. Non servire mai l’API e l’interfaccia tramite semplice HTTP: [attiva prima HTTPS](/docs/self-hosting/securing-rportd-with-https/).
{{< /hint >}}

## Aggiornarla {#update-it}

Estrai una release più recente sopra la doc root nello stesso modo; non serve alcun riavvio. Se vuoi una copia pulita, rimuovi prima i vecchi file. Mantieni l’interfaccia e il server su release corrispondenti: una nuova interfaccia potrebbe chiamare route dell’API che un server meno recente non ha.

## Cosa viene mostrato {#what-shows-up}

L’interfaccia chiede al server cosa supporta (`GET /api/v1/status`) e mostra solo quelle pagine. Un server standalone su SQLite mostra dispositivi, tunnel, comandi, script, pianificazioni, la libreria, la cassaforte, gli utenti e il registro di audit. Un server su [Postgres](/docs/self-hosting/postgres/) può mostrare anche organizzazioni, membri e inviti, utilizzo, fatturazione e la console dell’operatore, a seconda di ciò che attivi. Con [Accedi con Google o Microsoft](/docs/self-hosting/oidc/) la pagina di accesso mostra un pulsante per ogni provider accanto al modulo della password.

## Analisi statistiche (disattivate per impostazione predefinita) {#analytics-off-by-default}

L’interfaccia non invia nulla a terze parti, a meno che tu non lo attivi. Per misurare le visite alle pagine pubbliche con un tuo container di [Google Tag Manager](https://tagmanager.google.com/), imposta il suo ID nella sezione `[api]`:

```text
[api]
  gtm_container_id = "GTM-XXXXXXX"
```

Con questa impostazione, e solo con essa:

* Tag Manager viene caricato solo sulle pagine pubbliche, mentre nessuno ha effettuato l’accesso: la home page, la pagina di accesso (e la sua pagina di ritorno da Google) e le pagine di registrazione. Le pagine riservate a chi ha effettuato l’accesso non lo caricano mai. Il passaggio da una pagina che lo ha caricato a una pagina riservata (per esempio effettuando l’accesso) è un caricamento completo della pagina, quindi dall’app non viene inviato nulla.
* Le visualizzazioni di pagina contengono solo il percorso della pagina, mai la sua query string o il suo frammento, dove viaggiano i codici di accesso e i token dei link inviati per email. Una pagina aperta con una query string o un frammento, come un link in un’email, non carica Tag Manager. L’unica eccezione è la pagina su cui termina una registrazione: dopo aver tolto il token o l’indirizzo email dalla barra degli indirizzi, e se la registrazione è riuscita, carica Tag Manager per inviare `procy_sign_up`, solo se il visitatore aveva già accettato.
* Le impostazioni predefinite di [Consent Mode v2](https://developers.google.com/tag-platform/security/guides/consent) negano qualsiasi archiviazione (`ad_storage`, `ad_user_data`, `ad_personalization`, `analytics_storage`) prima che il container venga caricato. Un banner chiede il consenso ai cookie di analisi: *Accetta* concede solo `analytics_storage`, il consenso pubblicitario resta negato. Il browser conserva la scelta per 12 mesi e *Impostazioni dei cookie* nel piè di pagina permette di modificarla.
* `rportd` non invia alcuna Content-Security-Policy, quindi non c’è nulla da modificare. Se il tuo reverse proxy ne aggiunge una, consenti `https://www.googletagmanager.com` (script, img, connect) e `https://*.google-analytics.com` e `https://*.analytics.google.com` (connect, img) sulle pagine dell’interfaccia.

I tag veri e propri, come un tag Google Analytics 4 che richiede `analytics_storage`, si configurano nel container di Tag Manager. A ogni visualizzazione di una pagina pubblica, compresa la prima, l’interfaccia invia a `dataLayer` un evento `procy_page_view` con `page_path`, `page_location` e `page_title`.

Altri due eventi sono pensati come eventi chiave. Vengono inviati solo dopo *Accetta*, con gli stessi tre campi della pagina:

* `procy_sign_up`: una registrazione è riuscita, anche se attende l’approvazione. `method` è `google`, `microsoft`, `generic` (un altro provider) o `email`. Non dice mai chi si è registrato.
* `procy_generate_lead`: un clic sull’indirizzo di contatto sotto i piani della pagina iniziale. `lead_type` è `sales`.
