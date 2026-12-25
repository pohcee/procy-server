---
title: "Interface web"
weight: 20
slug: web-ui
source_hash: 5b9a233bfac652985d3e87b19022052a8a7a326b9bedf7e2ed936475da7838be
---
{{< toc >}}

Instale a interface web do Procy no seu próprio servidor. Esta página é somente para auto-hospedagem: no [procy.sh](https://procy.sh), a interface já está lá.

A interface é um pacote de HTML estático, JavaScript e recursos, lançado separadamente do servidor. O `rportd` a serve a partir do seu `doc_root` no endereço da API, então a interface e a API compartilham uma única URL e não precisam de outro servidor web. Como o servidor, ela é código aberto sob a AGPL-3.0: o código está no [repositório procy-ui](https://github.com/pohcee/procy-ui).

## Instalar {#install-it}

1. Na seção `[api]` do `rportd.conf`, escute em um endereço que o seu navegador consiga alcançar e defina o doc root:

   ```text
   [api]
     address = "0.0.0.0:3000"
     doc_root = "/var/lib/rport/docroot"
   ```

2. Baixe o `procy-ui-<version>.zip` mais recente das [versões da interface](https://github.com/pohcee/procy-ui/releases/latest) e descompacte-o no doc root:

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

3. Reinicie o `rportd`, abra a URL da API em um navegador e faça login com um [usuário da API](/docs/api-and-cli/api-authentication/).

{{< hint type=caution >}}
O servidor normalmente fica exposto à internet. Nunca sirva a API e a interface por HTTP simples: [ative o HTTPS](/docs/self-hosting/securing-rportd-with-https/) primeiro.
{{< /hint >}}

## Atualizar {#update-it}

Descompacte uma versão mais recente sobre o doc root da mesma forma; não é preciso reiniciar. Remova antes os arquivos antigos se quiser uma cópia limpa. Mantenha a interface e o servidor em versões correspondentes: uma interface nova pode chamar rotas da API que um servidor mais antigo não tem.

## O que aparece {#what-shows-up}

A interface pergunta ao servidor o que ele suporta (`GET /api/v1/status`) e mostra somente essas páginas. Um servidor independente com SQLite mostra dispositivos, túneis, comandos, scripts, agendamentos, a biblioteca, o cofre, os usuários e o log de auditoria. Um servidor com [Postgres](/docs/self-hosting/postgres/) também pode mostrar organizações, membros e convites, uso, faturamento e o console do operador, dependendo do que você ativar. Com o [login com Google ou Microsoft](/docs/self-hosting/oidc/), a página de login mostra um botão por provedor ao lado do formulário de senha.

## Análise de dados (desativada por padrão) {#analytics-off-by-default}

A interface não envia nada a terceiros, a menos que você ative isso. Para medir as visitas às páginas públicas com o seu próprio contêiner do [Google Tag Manager](https://tagmanager.google.com/), defina o ID dele na seção `[api]`:

```text
[api]
  gtm_container_id = "GTM-XXXXXXX"
```

Com ele definido, e somente nesse caso:

* O Tag Manager carrega somente nas páginas públicas, enquanto ninguém está conectado: a página inicial, a página de login (e a página de retorno do Google) e as páginas de cadastro. As páginas de quem está conectado nunca o carregam. Sair de uma página que o carregou para uma página de quem está conectado (ao fazer login, por exemplo) é um carregamento completo de página, então nada é enviado a partir do aplicativo.
* As visualizações de página levam somente o caminho da página, nunca a query string nem o fragmento, por onde passam os códigos de login e os tokens dos links de e-mail. Uma página aberta com uma query string ou um fragmento, como um link de e-mail, não carrega o Tag Manager. A única exceção é a página em que um cadastro termina: depois de tirar o token ou o endereço de e-mail da barra de endereços, e se o cadastro deu certo, ela carrega o Tag Manager para enviar `procy_sign_up`, somente se o visitante já tinha aceitado antes.
* Os padrões do [Consent Mode v2](https://developers.google.com/tag-platform/security/guides/consent) negam todo o armazenamento (`ad_storage`, `ad_user_data`, `ad_personalization`, `analytics_storage`) antes de o contêiner carregar. Um banner pede permissão para cookies de análise: *Aceitar* concede somente `analytics_storage`, e o consentimento para anúncios continua negado. O navegador guarda a escolha por 12 meses, e *Configurações de cookies*, no rodapé da página, a altera.
* O `rportd` não envia nenhuma Content-Security-Policy, então não há nenhuma a alterar. Se o seu proxy reverso adicionar uma, permita `https://www.googletagmanager.com` (script, img, connect) e `https://*.google-analytics.com` e `https://*.analytics.google.com` (connect, img) nas páginas da interface.

As tags em si, como uma tag do Google Analytics 4 que exige `analytics_storage`, são configuradas no contêiner do Tag Manager. Em toda visualização de página pública, inclusive a primeira, a interface envia ao `dataLayer` um evento `procy_page_view` com `page_path`, `page_location` e `page_title`.

Outros dois eventos servem como eventos principais. Eles só são enviados depois de *Aceitar*, com os mesmos três campos de página:

* `procy_sign_up`: um cadastro foi concluído, mesmo que aguarde aprovação. `method` é `google`, `microsoft`, `generic` (outro provedor) ou `email`. Nunca diz quem se cadastrou.
* `procy_generate_lead`: um clique no endereço de contato abaixo dos planos da página inicial. `lead_type` é `sales`.
