---
title: "Login com Google ou Microsoft (OpenID Connect, SSO)"
weight: 80
slug: oidc
source_hash: 0e0834ba8f099234cbc1e8a3bc814708c981f5924f4fad7a6811f3a94473bd6b
---
{{< toc >}}

Permita que os usuários de um servidor auto-hospedado entrem com Google, Microsoft (contas corporativas e de estudante do Microsoft Entra ID) ou
outro provedor OpenID Connect, em vez de uma senha ou além dela. No [procy.sh](https://procy.sh), o login com Google e Microsoft
já está ativado. Com o `[oidc]` ativado, a página de login mostra um botão por provedor, como **Entrar com o Google** e
**Entrar com a Microsoft**, ao lado do formulário de senha. O servidor nunca vê uma senha do Google ou da Microsoft: o
provedor faz o login do usuário, e o servidor verifica o ID token que recebe de volta.

Um servidor, e uma organização, podem ter membros de todos os provedores ao mesmo tempo: a Alice entra com Google, o Bob com
Microsoft, e a mesma pessoa pode usar os dois para o mesmo login.

## Como as contas são associadas {#how-accounts-are-matched}

Todos os provedores funcionam do mesmo jeito: o endereço de e-mail da conta do provedor é associado a um login existente deste
servidor, seja porque o provedor garante o endereço, seja porque um código enviado a ele o confirma.

* **Um login nunca cria uma conta.** Ele entra em um login existente cujo nome de usuário é o endereço de e-mail da conta.
  Os endereços são comparados apenas em minúsculas ASCII; um endereço com qualquer outro caractere (uma letra parecida,
  como o sinal de Kelvin no lugar de K) não corresponde a nenhum login. Os usuários continuam vindo de um administrador, de um convite ou do
  [cadastro por conta própria](/docs/self-hosting/multi-tenancy/#self-service-signup), onde contas Google e Microsoft
  se cadastram do mesmo jeito. Adicionar um membro nunca diz qual provedor ele vai usar.
* **O provedor garante o endereço**, cada um à sua maneira:
  * **Google:** só endereços que o Google gerencia: contas do Gmail e do Google Workspace. Uma conta Google de consumidor
    registrada com outro endereço (que o titular talvez não controle mais) é recusada (`unmanaged_email`), assim como
    uma não verificada (`email_unverified`). O Google nunca recebe um código.
  * **Microsoft:** só um **membro** do tenant do token (`acct` 0, e nenhum `idp` que cite outro emissor) cujo
    tenant verificou o domínio do endereço (`xms_edov` true). Com `tenant` definido, também o endereço de um membro de um
    domínio que esteja nos `allowed_domains` desse provedor. Nunca o endereço de um convidado (`acct` 1): para um convidado, `xms_edov` só
    diz como o convidado entrou na própria organização, e o administrador do tenant que convida pode definir qualquer endereço para um convidado.
    Contas Microsoft pessoais (outlook.com, hotmail.com) são recusadas (`personal_account`).
  * **Outro provedor:** quando o ID token dele diz `email_verified`.
* **Caso contrário, um código confirma o endereço.** Veja [abaixo](#when-the-provider-doesnt-vouch-for-the-address). Uma
  conta Microsoft sem endereço de e-mail digita o endereço corporativo, que então é confirmado do mesmo jeito.
* **O primeiro login fixa a conta do provedor** ao login: o emissor e o subject do Google; o tenant da Microsoft
  e o object id do usuário (nunca o e-mail nem o UPN). Depois disso, o login é encontrado por essa fixação, mesmo que o e-mail
  mude, sem código, e uma conta diferente do mesmo provedor que depois reivindique o endereço é recusada
  (`account_mismatch`), inclusive a conta da mesma pessoa em outro tenant da Microsoft e inclusive depois de um código. Um login tem
  no máximo uma fixação por provedor, ou seja, uma conta Google e uma conta Microsoft. A política de login da organização é verificada
  antes de qualquer fixação, então um login recusado não vincula nada.
* **Um endereço só vincula um login enquanto ele não tiver fixação de outro provedor configurado.** Quem entra com
  Google e depois tenta a Microsoft recebe `other_provider` ("Esta conta já entra de outra forma. Entre dessa forma e depois adicione sua conta Microsoft
  em “Formas de entrar” no seu perfil"), mostrado só depois que o endereço é garantido ou confirmado. A pessoa a conecta pelo próprio perfil
  ([abaixo](#connect-another-provider)); os endereços não precisam coincidir.
* **Fixações de um provedor que não está mais configurado não trancam ninguém do lado de fora, mas também não abrem a conta.** Quando
  as únicas fixações de um login são de provedores removidos do `[oidc]` (por exemplo, um provedor genérico substituído por outro
  emissor), um login por um provedor configurado só o vincula pelo endereço depois de um **código enviado ao
  endereço**, qualquer que seja o provedor e o que ele garanta; o novo vínculo é comunicado por e-mail à conta e auditado.
  Sem `[smtp]`, esse login é recusado (`email_confirmation_unavailable`); a pessoa entra com a
  senha, ou um administrador remove as fixações antigas (abaixo). Remover um provedor por um tempo, portanto, nunca permite que
  outro assuma as contas dele só pelo e-mail.
* **Uma exceção mantém funcionando uma configuração que não mudou:** fixações gravadas pela versão anterior aos vários provedores
  (elas não têm grupo de emissor), por exemplo de um emissor substituído naquela época. O **provedor legado** (abaixo) vincula
  um login desses pelo endereço sem código, como aquela versão fazia, quando garante o endereço pelas regras daquela
  versão (um e-mail verificado; para o Google, um endereço do Gmail ou do Workspace), e só quando **todas** as fixações antigas do
  login forem desse tipo. O vínculo é auditado e, quando o servidor consegue enviar e-mails, comunicado à conta. Outro
  provedor, ou uma fixação gravada por esta versão (mesmo de um provedor removido depois), ainda precisa do código.
* **O emissor do Google é um só, com ou sem `https://`**: os ID tokens do Google podem chamá-lo de `accounts.google.com`, e
  versões anteriores o fixaram como vinha no token. Essas fixações são da mesma conta Google.
* **Remover fixações antigas em um servidor que não consegue enviar e-mails:** um administrador abre o membro na página **Usuários**
  e remove as contas de login dele, ou chama `GET /api/v1/users/{user}/oidc-identities` para vê-las e
  `DELETE /api/v1/users/{user}/oidc-identity` (todas as fixações; com `?provider=<id>`, as de um provedor configurado). As fixações de um
  provedor que não está mais configurado só saem com a chamada sem `provider`. O próximo login então vincula o login pelo
  endereço, por um provedor que o garanta.
* Um administrador remove uma fixação na página **Usuários** (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>`;
  sem `provider`, todas as fixações) quando alguém troca de conta; `GET /api/v1/users/{user}/oidc-identities` as lista,
  e os membros veem as próprias em `GET /api/v1/me/oidc-identities`. Renomear um login também remove as fixações. Toda nova
  fixação é gravada no log de auditoria e comunicada por e-mail à conta (quando o servidor consegue enviar e-mails).
* **Nenhum segundo fator do servidor.** O provedor impõe o próprio (verificação em duas etapas do Google, MFA ou Acesso Condicional do Microsoft
  Entra), então um login único não pede código TOTP nem 2FA. Para exigir um segundo fator de todos os
  membros, imponha-o no provedor.
* Um membro de várias organizações recebe o mesmo seletor de organizações de depois de um login com senha. A sessão é a mesma
  de um login com senha (token, duração, permissões) e lembra o provedor (`auth_provider` de
  `GET /api/v1/me`).

## Quando o provedor não garante o endereço {#when-the-provider-doesnt-vouch-for-the-address}

Uma conta Microsoft cujo tenant não verificou o domínio, um convidado, uma conta cujo token não tem `acct` ou `xms_edov`,
ou um provedor genérico sem `email_verified`: em vez de recusar, o servidor envia um código ao endereço, e a
página o pede. Uma conta Microsoft que não envia endereço primeiro pede o endereço corporativo da pessoa (`POST
/api/v1/oidc/confirm/email`); um endereço digitado nunca é considerado confiável antes de o código dele voltar.

* **É a caixa de correio que prova o endereço.** Digitar o código permite que a conta do provedor que pediu entre como o
  dono do endereço, então a página (`POST /api/v1/oidc/confirm/info`, a partir dos dados do servidor, nunca da URL) e
  o e-mail citam essa conta (o nome de login e o nome de exibição como o provedor os enviou e, para a Microsoft, o
  id do tenant) e dizem isso com clareza. O e-mail também informa o horário, o endereço do cliente e o navegador da solicitação. Quem
  recebe um código que não pediu o ignora: nada muda sem o código.
* O código tem 6 dígitos, vale por 10 minutos e 5 tentativas, uma única vez, e só no navegador que iniciou o login
  (`POST /api/v1/oidc/confirm`, com o cookie da confirmação). Ele é armazenado como hash. Uma página de código válida aberta em
  outro navegador é recusada, mas não conta como tentativa para o banimento por IP; uma inventada conta.
* No máximo 5 códigos por hora por endereço e por conta de provedor, e 20 por endereço de cliente (um endereço IPv6 conta
  pelo /64 dele), também para um endereço digitado. Cada contagem e o novo código dela são um único passo sob um bloqueio no banco de dados, então
  requisições paralelas em qualquer número de nós nunca passam de um limite.
* A página e o e-mail são os mesmos, tenha o endereço um login ou não; só depois do código certo o
  login diz "There is no account for …".
* O e-mail cita o servidor e a conta de provedor que pediu (para a Microsoft, o id do tenant) e diz para nunca
  repassar o código.
* Com o código certo, o login ou o cadastro continua como se o provedor tivesse garantido o endereço: a identidade é fixada, então os logins
  seguintes não precisam de código. Em um cadastro, o código é um passo do mesmo cadastro (o nome da organização é mantido).
* Cada passo fica no log de auditoria (`confirmation_sent`, `confirmation_wrong_code`, `confirmation_confirmed`) e
  funciona entre os nós de um cluster.
* **O servidor precisa conseguir enviar e-mails:** `[smtp]`, ou o serviço de e-mail do cadastro. Sem isso, esses logins são recusados
  com `email_confirmation_unavailable` (ou `email_required` quando a Microsoft não enviou endereço); os membros entram com
  a senha.

## Conectar outro provedor {#connect-another-provider}

Um membro que entra com um provedor adiciona outro no **Perfil**, em **Formas de entrar** (**Adicionar uma
conta Microsoft**). Todas as contas listadas ali abrem o mesmo usuário, e a linha da conta usada nesta sessão
indica isso. Funciona só
a partir de uma sessão iniciada **no site**: uma sessão criada por um login com senha (com o segundo fator, quando um
for exigido) ou por um login com provedor no site, ou criada a partir de uma sessão dessas ao trocar de organização. Nunca uma
sessão do `procy login` (nem mesmo uma aprovada por uma sessão do site), um token de API ou uma sessão de antes desta versão.
A sessão precisa ser dos últimos 15 minutos (caso contrário, `reauth_required`; entre de novo), e vale só para essa
sessão **e esse navegador**:

1. `POST /api/v1/me/oidc-connect {provider}` define um cookie que vincula a conexão a este navegador e retorna o
   endereço para onde o navegador vai (`GET /api/v1/oidc/login?connect=…`, válido uma vez por 2 minutos e só com o
   cookie: em qualquer outro navegador não faz nada).
2. O provedor faz o login da pessoa e manda o navegador de volta à interface web com um código de conexão.
3. A interface web mostra a conta do provedor vinda do servidor (`POST /api/v1/me/oidc-connect/pending {code}`) e o
   login que ela vai abrir, e pergunta **Adicionar esta forma de entrar?**; ela nunca conecta sozinha. Quando o
   endereço da conta não é o login, a pessoa primeiro confirma que os dois endereços são dela.
4. No clique, `POST /api/v1/me/oidc-connect/finish {code}` fixa essa conta.

Uma conexão iniciada por outra sessão, conta ou navegador é recusada (`connect_mismatch`), então um link que outra pessoa
envie não consegue anexar a conta dela à sua. O endereço da conta do provedor não precisa ser o do login. A conta recebe
um e-mail sobre isso, e o log de auditoria uma entrada (`connected`). O log de acesso (`access_log_file`) omite os
valores de uso único desses endereços (`connect`, o `code` e o `state` do provedor).

## Quem pode entrar e como {#who-may-sign-in-how}

Em um servidor autônomo (SQLite), todos os usuários podem usar tanto senha quanto login único. Em um servidor com
`[storage] backend = "postgres"`, cada membro entra com **senha**, com **login único** (qualquer provedor do
`[oidc]`) ou com **os dois** (o padrão). A configuração nunca cita um provedor:

* **Os operadores da plataforma** (membros de `_system`) entram só com login único, e só pelos provedores com
  `operators = true` (definido em todos os provedores da lista; veja [abaixo](#configure-the-server)); outro provedor recebe
  `operator_provider`. Um login com senha é recusado mesmo quando a conta tem senha, e
  `rportd org add-admin _system <email>` cria operadores sem senha.
* **Uma organização pode exigir login único.** Os administradores dela o ativam com a chave **Exigir login com …**
  na página **Organização** (API: `PUT /api/v1/organization/sign-in`; operadores:
  `PUT /api/v1/operator/organizations/{id}/sign-in`). Os logins com senha passam a receber 403 `oidc_required`, as sessões com senha
  terminam na próxima requisição (em outros nós, em até 15 segundos), e os novos membros são criados sem senha.
  Os membros continuam entrando com o provedor que usam. Um administrador só pode ativar isso enquanto está conectado com
  login único (qualquer provedor), para não trancar a si mesmo do lado de fora.
* **Por membro.** Um administrador define a forma de login de um membro na página **Usuários** (API: `sign_in` em
  `POST /api/v1/users` e `PUT /api/v1/users/{user}`). Os membros alteram a própria no perfil
  (`PUT /api/v1/me/sign-in`); "somente SSO" exige primeiro um login único. Os valores armazenados continuam sendo `both`,
  `password`, `oidc` e `service`.
* **Os tokens de API** não são senhas: eles continuam funcionando.
* **`procy login`** (a CLI) é aprovado na interface web e entra da mesma forma que a sessão que aprovou, inclusive o provedor.
* **As contas de serviço** servem para automação (CI, scripts) em organizações que exigem login único: elas nunca
  entram, então não precisam de conta de provedor nem de login por e-mail. Veja
  [contas de serviço](/docs/api-and-cli/api-authentication/#service-accounts).

A política só vale enquanto o `[oidc]` está ativado, então uma indisponibilidade do provedor ou um erro de configuração pode ser corrigido
desativando o `[oidc]`. As contas criadas sem senha continuam sem conseguir entrar com uma: uma senha vazia nunca
corresponde.

## Criar o cliente OAuth do Google {#create-the-google-oauth-client}

1. No [Google Cloud console](https://console.cloud.google.com/), escolha um projeto, abra **APIs & Services → OAuth
   consent screen** e configure-a: tipo de usuário **External** (ou **Internal** para permitir só o seu Workspace), o
   nome do app, um e-mail de suporte e apenas os escopos `openid`, `email` e `profile`.
2. Abra **APIs & Services → Credentials → Create credentials → OAuth client ID**, tipo de aplicativo **Web
   application**.
3. Em **Authorized redirect URIs**, adicione o callback do servidor, exatamente: `https://<api domain>/api/v1/oidc/callback`.
   O Google não permite curingas: cada domínio pelo qual a API é acessada precisa de uma entrada própria.
4. Salve e copie o ID do cliente e o segredo. Guarde o segredo em um arquivo que só o usuário com que o `rportd` roda consiga ler, por
   exemplo `/etc/rport/oidc-client-secret` com modo `0640`, dono `root`, grupo `rport`.

## Criar o app da Microsoft {#create-the-microsoft-app}

O login com Microsoft aceita contas corporativas e de estudante de qualquer tenant do Microsoft Entra ID (organizações do Microsoft 365), ou
de um único tenant. Você precisa de uma conta que possa registrar apps em um tenant seu; qualquer tenant serve, inclusive
um gratuito.

1. Abra o [Microsoft Entra admin center](https://entra.microsoft.com/) e depois **Entra ID → App registrations → New
   registration**.
2. Dê um nome a ele (os usuários veem o nome quando dão consentimento). Em **Supported account types**, escolha **Accounts in any
   organizational directory (Any Microsoft Entra ID tenant - Multitenant)**. Para um servidor de uma única empresa, escolha
   **Accounts in this organizational directory only (Single tenant)** e defina `tenant` (abaixo).
3. Em **Redirect URI**, escolha a plataforma **Web** e digite o callback do servidor, exatamente:
   `https://<api domain>/api/v1/oidc/callback`. Registre.
4. Em **Overview**, copie o **Application (client) ID** e, para um único tenant, o **Directory (tenant) ID**.
5. Adicione as claims opcionais do token **ID** (tabela abaixo). Aceite ativar a permissão `email` do Microsoft Graph
   quando for perguntado.
6. **API permissions** só precisa das permissões delegadas do Microsoft Graph `openid`, `email` e `profile` (o
   `User.Read` padrão pode ficar).
7. Abra **Certificates & secrets → Client secrets → New client secret** e copie o **Value** dele (não o secret ID)
   para um arquivo que só o usuário com que o `rportd` roda consiga ler, por exemplo `/etc/rport/oidc-microsoft-secret` com modo
   `0640`, dono `root`, grupo `rport`. Os segredos expiram (no máximo depois de 24 meses): anote a data e substitua o arquivo
   antes disso.

**Claims opcionais.** Em dezembro de 2026:

| Claim | O que faz aqui | Como adicionar | Sem ela |
| --- | --- | --- | --- |
| `email` | o endereço associado | **Token configuration → Add optional claim**, tipo **ID** | a pessoa digita o endereço e o confirma com um código |
| `acct` | distingue membros (0) de convidados (1) | da mesma forma | todo primeiro login precisa de um código |
| `xms_edov` | o domínio é verificado | em **Manifest** (veja abaixo) | todo primeiro login precisa de um código, a menos que `tenant` e `allowed_domains` garantam o endereço |
| `idp` | cita o emissor de origem de um convidado | nada: a Microsoft a envia quando é diferente do emissor | — |

O portal não lista mais `xms_edov`: abra **Manifest** e adicione `{"name": "xms_edov", "essential": false}` a
`optionalClaims.idToken`. O portal pode avisar que essa não é uma claim opcional válida; a claim é enviada mesmo assim.

O servidor não usa `upn`, `preferred_username`, `verified_primary_email` nem `verified_secondary_email`. Nunca
ative **`acceptMappedClaims`** no manifesto e não atribua ao app uma política de mapeamento de claims: qualquer uma das duas permite que um
administrador de tenant reescreva claims como `email` nos tokens em que este servidor confia.

**Aprovação por cada organização.** Muitos tenants não deixam os usuários consentirem com apps de um editor não verificado, então
o primeiro login deles termina com `admin_consent_required`. A página então mostra ao administrador do tenant um link,
`https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`, que o leva à Microsoft para aprovar o app
para a organização inteira e de volta à página de login (com `&signup=1`, de volta à página de cadastro, onde a
pessoa conclui o cadastro depois com o nome de organização que digitou). Verificar-se como editor (**Branding &
properties → Publisher verification**, que exige um ID do Microsoft AI Cloud Partner Program) torna a aprovação mais rara, mas
é opcional.

Uma nuvem nacional usa a própria autoridade como `issuer`, por exemplo `https://login.microsoftonline.us/organizations/v2.0`.

## Configurar o servidor {#configure-the-server}

Liste uma tabela `[[oidc.providers]]` por provedor. A ordem é a ordem dos botões.

```toml
[oidc]
  enabled = true
  ## O redirect URI registrado em todos os provedores.
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  ## A interface web para onde um login volta (a página /auth/oidc dela). Padrão: o esquema e o host de redirect_url.
  #ui_url = "https://procy.example.com"

[[oidc.providers]]
  ## Um id curto: letras minúsculas, dígitos e "-". Ele é armazenado com cada fixação e sessão: não o altere.
  id = "google"
  ## google, microsoft ou generic
  type = "google"
  client_id = "1234-abc.apps.googleusercontent.com"
  ## O segredo do cliente é lido só deste arquivo, nunca da própria configuração.
  client_secret_file = "/etc/rport/oidc-client-secret"
  ## Só estes domínios do Google Workspace (claim hd).
  #allowed_domains = ["example.com"]
  ## Os operadores da plataforma podem entrar por este provedor: obrigatório, e true em pelo menos um provedor.
  operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Padrão: contas corporativas e de estudante de qualquer tenant.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## Uma única empresa: o Directory (tenant) ID dela.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Só estes domínios de e-mail. Com tenant, o endereço de um membro em um deles conta como garantido.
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

* **`tenant`** (só Microsoft) admite um único tenant: qualquer outro recebe `wrong_tenant`, verificado tanto pela claim `tid`
  quanto pelo emissor. Os endereços dos membros dele em um domínio de `allowed_domains` passam a contar como garantidos sem
  `xms_edov`, porque o próprio diretório dessa empresa os garante. Outros endereços, convidados (contas convidadas de
  fora) e todos quando a claim `acct` falta precisam de `xms_edov` ou de um código.
* **`operators`** precisa estar definido em todas as entradas `[[oidc.providers]]` e ser true em pelo menos uma, ou o servidor
  não inicia. O log de inicialização lista os provedores que os operadores podem usar. A forma antiga, de um único provedor, permite
  operadores, como antes.
* **O provedor legado** é aquele que as versões anteriores, que tinham um único provedor, usavam: as sessões, os logins pendentes
  e as aprovações de `procy login` delas não registram um provedor e contam como dele, e as sessões e os códigos de login dele
  mantêm os formatos que essas versões aceitam. Ele é fixo, nunca o primeiro da lista por posição: o provedor da
  forma de provedor único; senão, o que tiver `legacy = true` (no máximo um); senão, o provedor do tipo `google`. Marque o seu
  provedor anterior com `legacy = true` quando ele não for o Google. Sem um provedor legado, as sessões que não citam nenhum terminam, toda
  sessão tem o formato mais novo, e os logins que só versões anteriores fixaram precisam de um código por e-mail; o servidor registra um
  aviso na inicialização. Reordenar a lista não muda nada.
* Pode haver um único provedor `microsoft`; um provedor genérico não pode usar o emissor do Google.

A forma antiga, de um único provedor, ainda funciona e equivale a um provedor (id `google` quando `issuer` é o do Google ou não está
definido; senão, id `oidc` do tipo generic):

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

Para adicionar a Microsoft a ela, mova `issuer`, `client_id`, `client_secret_file`, `allowed_domains` e `button_label` para
um `[[oidc.providers]]` com `id = "google"` (ou `id = "oidc"`, `type = "generic"` e `legacy = true` para outro
emissor), para que as fixações e sessões existentes mantenham o provedor. Misturar as duas formas é um erro.

O servidor lê os arquivos de segredo na inicialização e se recusa a iniciar quando um está ausente ou vazio. O documento de
descoberta e as chaves de um provedor são buscados no primeiro login dele, então o servidor inicia mesmo quando um provedor não pode ser
alcançado. `redirect_url` e os emissores precisam ser `https` (`http` simples só para `localhost` e endereços de loopback).

Em um [cluster](/docs/self-hosting/postgres/#run-several-nodes), dê a todos os processos de API as mesmas configurações de `[oidc]`. Um
login pode começar em um nó e voltar por outro: os logins pendentes e os códigos ficam no banco de dados. Remover
um provedor do `[oidc]` interrompe as sessões dele a partir da próxima requisição: elas são recusadas enquanto o provedor não estiver
configurado. Se você o configurar de novo com o mesmo ID antes de elas expirarem, elas voltam a funcionar. Para encerrá-las de vez, exclua
as sessões das pessoas envolvidas (`DELETE /api/v1/users/{user_id}/sessions`).

### Atualizar e reverter um cluster {#upgrading-and-rolling-back-a-cluster}

Para adicionar um provedor, primeiro atualize todos os nós para uma versão que conheça `[[oidc.providers]]`, depois a interface web, e só
então altere a configuração: um nó anterior não consegue ler a nova forma. Enquanto nós das duas versões rodam, os
anteriores recusam o que só os mais novos devem aceitar:

* uma sessão de qualquer provedor que não seja o legado é assinada com HS384, e os nós anteriores só aceitam HS256: eles respondem
  401, e a interface web faz login de novo no nó que alcançar;
* o código de login dela é procurado em um formato que os nós anteriores não encontram, então eles não conseguem transformá-lo em uma sessão do
  único provedor deles;
* um login pendente de outro provedor que volta a um nó anterior falha nas verificações (o provedor errado
  resgata o código).

* sobre https, o cookie de login agora é `__Host-procy_oidc` (definido só por este host, caminho `/`), onde as versões anteriores
  usavam `procy_oidc`. Um login iniciado em um nó anterior ainda termina em um mais novo, que aceita o cookie antigo
  só para isso: um login pendente ou um código de login que um nó anterior gravou (ele não cita provedor), nunca um que um
  nó mais novo gravou, uma confirmação ou uma conexão. Um login iniciado em um nó mais novo e terminado em um anterior falha
  com "started in another browser", e a pessoa entra de novo. O cookie antigo pode ser abandonado na versão
  seguinte a esta, quando todos os nós estiverem rodando esta.

As sessões do provedor legado, as sessões com senha e os tokens de API funcionam em todos os nós. **Notas de atualização:**

* As fixações de um provedor que você remove não bloqueiam mais outros provedores; essas contas só se vinculam pelo e-mail depois de um
  código enviado por e-mail, exceto as fixações que versões anteriores gravaram, que o provedor legado ainda vincula pelo e-mail como antes (veja
  [Como as contas são associadas](#how-accounts-are-matched)). Sem `[smtp]`, remova as fixações antigas como descrito ali.
* Com a forma de lista, mantenha um provedor legado (`legacy = true` no seu provedor anterior, a menos que seja o Google). O
  servidor registra um aviso na inicialização quando não há nenhum.
* Um login, uma confirmação e uma conexão têm cada um o próprio cookie (`procy_oidc`, `procy_oidc_confirm`,
  `procy_oidc_connect`, sobre https com `__Host-`), guardado por navegador, então uma segunda aba não estraga a primeira.

Para reverter:

1. Coloque de volta a configuração de provedor único (ou uma lista só com o provedor legado) em todos os nós e reinicie-os:
   as sessões dos outros provedores terminam na próxima requisição.
2. Instale a versão anterior. Ela recusa qualquer sessão restante de outro provedor (HS384); essas pessoas entram
   de novo com o provedor legado ou com a senha.
3. As fixações, os códigos e as conexões ficam no banco de dados para a próxima atualização; a versão anterior os ignora.

## Como um login funciona {#how-a-sign-in-works}

1. O botão manda o navegador para `GET /api/v1/oidc/login?provider=<id>` (sem `provider`, como as interfaces web anteriores
   enviam: o primeiro provedor da lista). O servidor armazena um login pendente (provedor, state aleatório, nonce e
   verificador PKCE; válido por 10 minutos, usado uma vez), vincula-o a este navegador com um cookie (sobre https,
   `__Host-procy_oidc`, que nenhum outro host, nem mesmo um subdomínio irmão, consegue definir ou sombrear; uma requisição com dois desses
   cookies é recusada) e redireciona para o provedor. O navegador guarda um único valor desses para todos os logins (uma
   confirmação e uma conexão têm cookie próprio), então um login em uma segunda aba não estraga o da primeira.
2. O provedor manda o navegador de volta para `GET /api/v1/oidc/callback`. O servidor verifica o cookie, resgata o código
   com o verificador PKCE do provedor com que o login começou (nunca um que a requisição cite) e verifica o ID
   token: assinatura, emissor (para a Microsoft, o emissor do próprio tenant do token), audiência (o client ID), expiração
   e nonce. O e-mail precisa estar verificado como descrito acima, e `allowed_domains` se aplica.
3. Quando o provedor não garante o endereço, o servidor envia um código por e-mail, e a página o pede (acima).
   Caso contrário, e depois do código certo, o servidor verifica a política de login, fixa a conta e redireciona para a
   página `/auth/oidc` da interface com um código de login de uso único no fragmento da URL (válido por 5 minutos), ou com um
   erro. A página troca o código por uma sessão em `POST /api/v1/oidc/token`. Só o navegador
   que iniciou o login consegue fazer isso (o cookie vai junto), então ninguém consegue fazer outra pessoa entrar na própria
   conta dele com um link.

**Mantenha outras páginas web fora deste nome de host.** Os cookies não separam portas: uma página servida no próprio nome
de host do servidor em outra porta, como a página web de um dispositivo por um túnel, recebe os cookies de vinculação e pode definir os próprios.
Com isso, ela poderia fazer um visitante entrar na conta do próprio dono da página (login CSRF); ela não consegue assumir um login ou uma
conexão, que também precisam dos valores de uso único que só as páginas do próprio servidor veem. Dê aos túneis outro nome de host
(`[server] tunnel_host`).

Logins únicos que falham não contam para os banimentos por tentativa de senha; só códigos de login inventados em
`POST /api/v1/oidc/token` contam contra o endereço IP. Todo login, com falha ou com sucesso, é gravado no log
de auditoria (aplicação `auth.oidc`, com o id do provedor); as falhas que não pertencem a nenhuma organização vão para o log de auditoria dos
operadores da plataforma.

## Gerenciar operadores {#managing-operators}

```shell
# adiciona um operador da plataforma: sem senha; ele entra por um provedor de operadores como ops@example.com
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
# remove um (as sessões e os tokens de API terminam; o último permanece, a menos que se use --force)
rportd org remove-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Os operadores também podem adicionar e remover operadores na página **Operadores** do site, com uma conta Google ou Microsoft,
indistintamente. Seja como for feito, os outros operadores (e o removido) recebem um e-mail sobre isso, citando quem fez e
como desfazer; uma alteração pela linha de comando é comunicada por e-mail a todos os operadores. Renomear o login de um operador também gera e-mail,
para os dois endereços: a renomeação desvincula a conta Google ou Microsoft dele, e quem tiver o novo endereço vincula
a sua no primeiro login. Veja [os operadores são avisados sobre novos
operadores](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Veja em [organizações](/docs/self-hosting/multi-tenancy/) tudo o mais que os operadores fazem.
