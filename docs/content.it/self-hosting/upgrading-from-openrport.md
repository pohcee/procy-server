---
title: "Passare da OpenRPort a Procy"
weight: 120
slug: upgrading-from-openrport
source_hash: 36fd4a27c2e96580b0b51044ff23bc0feef5dca92aade34ad457d11f93e5d4b6
---

{{< toc >}}

Un server [OpenRPort](https://github.com/openrport/openrport) può essere aggiornato a Procy sul posto. I binari, il file di configurazione e la directory dei dati mantengono i loro nomi (`rportd`, `rport`, `/etc/rport/rportd.conf`) e Procy migra i database SQLite al primo avvio.

## Cosa resta compatibile {#what-stays-compatible}

* **Client.** I client OpenRPort (testati con la versione 0.9.14) si connettono a un server Procy senza modifiche, e i loro tunnel, comandi, script e caricamenti di file continuano a funzionare. Non devi aggiornare i client contemporaneamente al server. Anche un client Procy si connette a un server OpenRPort.
* **Dati.** Client, credenziali dei client, utenti e gruppi, tunnel salvati, pianificazioni, client group, cronologia dei job, comandi e script salvati e la cassaforte vengono tutti mantenuti. I token API e le sessioni di accesso restano validi.
* **Configurazione.** Ogni impostazione di OpenRPort viene ancora accettata. Alcuni valori ora vengono rifiutati o richiedono un’impostazione aggiuntiva; vedi [modifiche alla configurazione](#config-changes).

## Aggiornare il server {#upgrade-the-server}

1. Ferma il server: `sudo systemctl stop rportd`.
2. **Esegui un backup della directory dei dati** (`data_dir` in `rportd.conf`, di solito `/var/lib/rport`). Procy migra i database e OpenRPort non può più aprirli in seguito, quindi il backup è la tua unica via per tornare indietro.
3. Scarica `rportd_<version>_linux_x86_64.tar.gz` dalla [release più recente](https://github.com/pohcee/procy-server/releases/latest) e sostituisci il binario `rportd` (di solito `/usr/local/bin/rportd`).
4. Avvia il server: `sudo systemctl start rportd`. I client si riconnettono da soli e i loro tunnel ritornano.
5. Se non si avvia, controlla il log (`journalctl -u rportd`). Ogni errore di configurazione indica l’impostazione a cui si riferisce; vedi [modifiche alla configurazione](#config-changes).

L’interfaccia web di OpenRPort non è testata con Procy. Installa invece l’[interfaccia web di Procy](/docs/self-hosting/web-ui/).

## Modifiche alla configurazione {#config-changes}

### I valori di esempio vengono rifiutati {#example-values-are-refused}

Procy non si avvia con i valori segnaposto della configurazione di esempio:

| Impostazione | Valore rifiutato |
| ------- | ------------- |
| `[server] key_seed` | `<YOUR_SEED>` |
| `[server] auth` | `clientAuth1:1234` |
| `[api] auth` | `admin:foobaz` |
| `[api] jwt_secret` | `<YOUR_SECRET>`, il valore di esempio della documentazione o qualsiasi valore più corto di 16 caratteri |

Se il tuo server usa ancora uno di questi, ti servono nuovi valori, e due delle modifiche riguardano i tuoi client:

* **Un nuovo `key_seed` dà al server una nuova impronta digitale.** Aggiorna `fingerprint` nel `rport.conf` di ogni client, altrimenti i client si rifiutano di connettersi con `ssh: handshake failed: invalid fingerprint`.
* **Nuove credenziali dei client** in `[server] auth` significano aggiornare `auth` nel `rport.conf` di ogni client.

Per `jwt_secret` puoi anche eliminare la riga. In tal caso Procy genera un segreto e lo salva nella directory dei dati, il che fa uscire tutti una volta.

### L’autenticazione tramite intestazione richiede proxy attendibili {#header-authentication-needs-trusted-proxies}

Se fai accedere gli utenti tramite un reverse proxy con `[api] auth_header`, elenca gli indirizzi dei proxy in `[api] trusted_proxies`, per esempio `trusted_proxies = ["127.0.0.1"]`. Senza questa impostazione Procy non si avvia. Inoltre:

* Gli utenti sconosciuti non vengono creati al primo accesso, a meno che tu non imposti `create_missing_users = true`. OpenRPort li creava ogni volta che l’autenticazione tramite intestazione era attiva.
* Gli utenti creati in questo modo non ricevono alcun gruppo, a meno che tu non imposti `default_user_group`. OpenRPort li inseriva in Administrators.

### Indirizzi IP dei client dietro un reverse proxy {#client-ip-addresses-behind-a-reverse-proxy}

Procy legge `X-Forwarded-For` solo dagli indirizzi in `[api] trusted_proxies`. Se l’API si trova dietro un reverse proxy e quell’impostazione è vuota, il server si avvia, ma il registro di audit, le sessioni e i blocchi degli accessi registrano l’indirizzo del proxy invece di quello dell’utente. Aggiungi il proxy a `trusted_proxies`.

## Modifiche ai permessi {#permission-changes}

### Gli utenti di `auth` o `auth_file` sono ora riservati agli amministratori {#users-from-auth-or-auth_file-are-now-admin-only}

OpenRPort consentiva agli utenti esterni al gruppo Administrators di eseguire comandi, aprire tunnel e leggere la cassaforte quando provenivano da `[api] auth` o `auth_file`, che non possono memorizzare i permessi dei gruppi. Procy lo rifiuta. Solo gli amministratori possono usare comandi, script, tunnel, la cassaforte e le pianificazioni, e il server registra un avviso all’avvio.

Se hai utenti non amministratori, spostali in un [database degli utenti](/docs/self-hosting/user-authentication/) con `auth_group_details_table`, dove puoi dare ai loro gruppi i permessi di cui hanno bisogno. L’alternativa è aggiungerli ad Administrators.

### Comandi e script condividono un unico permesso {#commands-and-scripts-share-one-permission}

Il permesso separato `scripts` non esiste più. Un gruppo che può eseguire comandi può eseguire anche script. I client continuano ad applicare le proprie impostazioni, quindi un client con gli script remoti disattivati rifiuta comunque gli script.

## Altre differenze {#other-differences}

* **L’abbinamento è integrato.** I comandi di una riga di "Installa client" non usano più pairing.openrport.io. Attiva l’[abbinamento](/docs/devices/client-pairing/) di Procy con la sezione `[pairing]`.
* **Voci della libreria integrate.** Al primo avvio Procy aggiunge alcune voci alla libreria di comandi e script, come gli aggiornamenti del client e del sistema operativo.
* **Postgres.** SQLite resta il valore predefinito. Per passare a Postgres in seguito, vedi [Postgres e cluster](/docs/self-hosting/postgres/).
