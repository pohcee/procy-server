---
title: "Organizações (multi-tenant)"
weight: 70
slug: multi-tenancy
source_hash: 9fa2627356a39c75def357ac2b9c26cdcd92dbe91041f7eff08c0301ebce8861
---
{{< toc >}}

Atenda vários clientes ou equipes separados (organizações) a partir de uma única instalação auto-hospedada do Procy. No [procy.sh](https://procy.sh), toda conta já pertence a uma organização, e [organizações e membros](/docs/hosted/organizations/) explica como gerenciar a sua; esta página é para quem opera um servidor assim por conta própria.

Há duas formas:

* **Organizações no Postgres.** Um servidor (ou um [cluster](/docs/self-hosting/postgres/#run-several-nodes)) no Postgres atende muitas organizações por trás de uma URL para a interface e outra para os dispositivos. Os operadores da plataforma criam e suspendem organizações; os administradores de cada organização gerenciam os seus próprios usuários e dispositivos. É isso que o procy.sh executa.
* **Instâncias separadas.** Vários processos `rportd` isolados em um mesmo host, cada um com a sua própria configuração, diretório de dados e portas. É simples e funciona com SQLite, mas nada é compartilhado: cada instância tem a sua própria URL, usuários e impressão digital.

## Instâncias separadas {#separate-instances}

Salve este modelo do systemd como `/etc/systemd/system/rportd@.service` (o `@` é importante):

```text
[Unit]
Description=Procy server instance %i
ConditionFileIsExecutable=/usr/local/bin/rportd

[Service]
ExecStart=/usr/local/bin/rportd -c /etc/rport/instances/rportd.%i.conf
LimitNOFILE=1048576
User=rport
Restart=always
RestartSec=120

[Install]
WantedBy=multi-user.target
```

Coloque um arquivo de configuração por instância em `/etc/rport/instances/`, cada um com o seu próprio `data_dir`, arquivo de log, listener de clientes e portas da API. Inicie uma instância com `systemctl enable --now rportd@<name>`.

## Organizações no Postgres {#organizations-on-postgres}

Configure primeiro o [armazenamento no Postgres](/docs/self-hosting/postgres/). No SQLite, nada disso existe.

Cada organização é um tenant: os seus usuários, dispositivos, jobs, cofre e log de auditoria são mantidos separados pelo servidor e pela segurança em nível de linha (row-level security) do Postgres. Os dispositivos de todas as organizações se conectam ao mesmo listener de clientes. Os client auth ids são únicos no servidor, então o id com o qual um dispositivo faz login diz ao servidor a organização dele; criar uma credencial cujo id outra organização usa falha (HTTP 409).

### Operadores da plataforma {#platform-operators}

Os operadores da plataforma gerenciam as organizações. Eles são os administradores da organização reservada `_system`, que o `rportd migrate` cria. Em `_system`, eles veem somente a própria conta, os operadores, o log de auditoria de `_system` e o console do operador; eles não podem ver dispositivos nem dados de outras organizações, a menos que entrem em uma, o que é comunicado aos administradores dela (veja [Operadores que entram em uma organização](#operators-joining-an-organization)). Nenhum dispositivo pode pertencer a `_system`.

Os operadores entram somente com login único (SSO), então ative primeiro o [login com Google ou Microsoft](/docs/self-hosting/oidc/). Depois, adicione o primeiro operador pelo endereço de e-mail da conta dele em um provedor que permita operadores (`operators = true`). Um operador que entra por um provedor com `operators = false` é recusado com `operator_provider`: defina `operators = true` nesse provedor e reinicie o servidor.

```shell
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Com o `[oidc]` ativado, o operador não recebe nenhuma senha. Ele abre a interface, escolhe o botão desse provedor (como **Entrar com o Google** ou **Entrar com a Microsoft**) e encontra o **Console do operador**: uma visão geral, as organizações com os seus membros, dispositivos, uso e atividade, cadastros e convites pendentes, exclusões, uso e faturamento da plataforma, os servidores de um cluster e o log de auditoria dos operadores.

**Servers** lista os nós de um [cluster](/docs/self-hosting/postgres/#run-several-nodes) que mantêm conexões de dispositivos: o status de cada nó a partir do seu heartbeat (*live* até um minuto, *stale* até um dia, *gone* depois disso, ainda listado no final), a versão, o papel, os dispositivos online e as suas organizações, as conexões e desconexões das últimas 24 horas, e o tráfego dele hoje e no período. A página de um nó acrescenta um gráfico diário, as organizações nele, os seus dispositivos e as suas conexões recentes. O tráfego é contado por nó com a [medição do uso](/docs/self-hosting/payment-provider/) ativada, a partir da versão que adicionou esta visão; o tráfego mais antigo não é atribuído a um nó. Um nó em uma versão mais antiga não mostra versão nem papel até ser atualizado.

O tráfego de saída, aqui e no **Out** da visão geral, são os bytes de túneis para os usuários mais os bytes da API, sem os bytes que terminaram no servidor e seguiram como bytes da API (terminais, áreas de trabalho e unidades no site, `procy connect`): esses contam uma vez. Os servidores 0.37 e anteriores não medem essa parte, então os dias anteriores à atualização, e o tráfego dos nós 0.37 em um cluster misto, ainda a contam duas vezes; os números já mostrados para esses dias não mudam.

**Platform usage** lista o uso de cada organização em um mês: transferência, tráfego do site e da API, gravações armazenadas e um custo estimado pelas tarifas de `[metering]`, com os seus custos fixos mensais à parte. A página pode testar outras tarifas e exportar os números em CSV. Veja as [estimativas de custo para operadores](/docs/self-hosting/payment-provider/#cost-estimates-for-operators): elas são somente para os operadores.

### Gerenciar organizações {#manage-organizations}

Pela CLI (`--dsn` é o dono do schema ou a role da aplicação; padrão `[storage] dsn`):

```shell
rportd org add acme "Acme Corp" --device-limit 50 -c /etc/rport/rportd.conf
rportd org add-admin acme alice@example.com -c /etc/rport/rportd.conf
rportd org list -c /etc/rport/rportd.conf                     # --json para JSON
rportd org set-limit acme 100 -c /etc/rport/rportd.conf       # ou "unlimited"
rportd org suspend acme -c /etc/rport/rportd.conf
rportd org activate acme -c /etc/rport/rportd.conf
rportd org remove-admin acme alice@example.com -c /etc/rport/rportd.conf
```

* `add-admin` adiciona um login ao grupo Administradores da organização. Um novo login recebe uma senha gerada, exibida uma única vez, que precisa ser trocada no primeiro login, a menos que ele precise usar login único (operadores e organizações que exigem login único): nesse caso, não recebe nenhuma. Um login que já tem uma conta é convidado e se torna administrador quando aceita.
* `add-admin --reason "…"` informa um motivo (uma linha, no máximo 500 caracteres) que os administradores da organização veem no e-mail sobre isso (veja [Operadores que entram em uma organização](#operators-joining-an-organization)).
* `remove-admin` remove a participação, com as sessões e os tokens de API dela ali, e também a conta, quando essa era a última organização dela. O último administrador permanece, a menos que você adicione `--force`. O administrador removido e os que restam recebem um e-mail sobre isso (veja [Operadores que entram em uma organização](#operators-joining-an-organization)).
* Com a organização `_system`, `add-admin` e `remove-admin` adicionam e removem operadores: todos os operadores recebem um e-mail sobre isso (veja [Os operadores são avisados sobre novos operadores](#the-operators-are-told-of-new-operators)).
* `suspend` vale a partir da próxima requisição: os usuários da organização não conseguem entrar, as sessões e os tokens de API deles param de funcionar, e os dispositivos dela são recusados quando se conectam (os conectados permanecem até se reconectarem). `activate` desfaz isso.

As mesmas ações estão no console do operador e na API do operador em `/api/v1/operator` (tag *Operator* na [referência da API](/docs/api/)). Somente os operadores podem usá-la: as outras organizações recebem 404, e os outros usuários de `_system`, 403. Toda alteração, pela API ou pela CLI, é gravada no log de auditoria de `_system`.

As visões do console são **somente metadados**: contagens, uso, nomes, versões e sistemas operacionais dos dispositivos, aplicações, ações, usuários e endereços do log de auditoria. Nunca o conteúdo dos dispositivos, a saída de comandos, arquivos, valores do cofre, endereços ou tags dos dispositivos, nem os corpos das requisições e respostas da auditoria.

### Operadores que entram em uma organização {#operators-joining-an-organization}

Um operador que precisa ver mais do que metadados torna a si mesmo (ou outro operador) membro da organização, normalmente como administrador: no console, com `POST /api/v1/operator/organizations/{id}/admins`, ou com `rportd org add-admin`. Um operador que adiciona a si mesmo entra na hora; qualquer outra conta existente é convidada e entra quando aceita. Como administrador, ele passa a ver tudo na organização.

Os administradores da organização ficam sabendo de toda forma pela qual um operador obtém acesso aos dados ou dispositivos da organização:

* **Quando:**
  * um operador entra (na hora, ou aceitando um convite, inclusive um enviado por um administrador da organização), um operador que é membro recebe mais grupos, ou um membro da organização se torna operador (entra em `_system`). Todo membro de `_system` conta aqui como operador;
  * a API do operador ou o `rportd org add-admin` adiciona **qualquer** login, operador ou não (uma conta nova ou uma existente), ou convida um: quando o convite é feito, e de novo quando é aceito. Criar uma nova organização e o seu primeiro administrador não avisa ninguém (não há ninguém antes deles), mas qualquer adição posterior é comunicada aos administradores que já existiam;
  * um operador move um dispositivo para fora da organização (`POST /api/v1/operator/organizations/{id}/clients/{client_id}/move`, com um `reason` opcional): o e-mail cita o dispositivo e a organização para a qual ele foi. A organização de destino também recebe um e-mail, que cita o dispositivo, mas não de onde ele veio ("outra organização");
  * um operador baixa a exportação da organização (`GET /api/v1/operator/organizations/{id}/export`, com um `?reason=` opcional): o aviso é gravado antes de a exportação ser entregue, e sem ele não há exportação (nem uma entrada de auditoria dela). As senhas das contas e as credenciais armazenadas ficam de fora de uma exportação, mas scripts e configurações podem conter segredos que alguém digitou neles;
  * `rportd org remove-admin` remove um membro: o membro removido e os administradores que restam recebem um e-mail (veja [Administradores que um operador afastou](#administrators-an-operator-pushed-out));
  * um operador que é membro altera membros no site ou com a API da organização (uma sessão que trocou para ela, ou um dos tokens de API dela): adicionar, convidar, alterar grupos e remover membros contam como na API do operador. Tirar **Administradores** de alguém também envia um e-mail a essa pessoa. Um operador que sai da organização não avisa ninguém (ele abre mão do acesso), e o operador que faz uma alteração não recebe e-mail sobre ela. Um operador que também é um administrador comum da sua própria organização pode fazer tudo isso como antes: é comunicado, não recusado. Enquanto o servidor não conseguir verificar se o usuário conectado é um operador (o banco de dados não responde), ele recusa essas alterações de membros (`POST /users`, `PUT` e `DELETE /users/{id}`, `POST /organization/members`, `PUT` e `DELETE /user-groups/{name}`, e as alterações de login abaixo) em vez de fazê-las sem aviso;
  * um operador que é membro altera a forma como **outro** membro entra: renomeia o login dele (`PUT /users/{id}`), define uma nova senha, um segundo fator ou para onde vão os códigos dele (`PUT /users/{id}`), altera o método de login dele, remove o segundo fator dele (`DELETE /users/{id}/totp-secret`), desvincula o login do Google, da Microsoft ou outro (`DELETE /users/{id}/oidc-identity`), cria, prorroga ou revoga o token de API de uma conta de serviço (`/users/{id}/tokens`), ou exclui a chave SSH dele (`DELETE /users/{id}/ssh-keys/{key_id}`). O membro recebe o e-mail junto com os administradores; um membro renomeado, no endereço antigo e no novo. O e-mail e a entrada de auditoria dizem o que mudou (`login`, `password`, `second_factor`, `second_factor_address`, `sign_in_method`, `identity`, `token`, `ssh_key`), nunca a senha, o token, a chave ou o código em si. Depois de várias renomeações, o e-mail vai para o primeiro endereço, não para os intermediários (que podem ser do operador, ou de um estranho por erro de digitação). As alterações na própria conta do operador não avisam ninguém. Marcar uma senha como expirada e encerrar as sessões de alguém (`DELETE /users/{id}/sessions`) não são comunicados: não dão a ninguém uma forma de entrar.
* **E-mail:** para todos os administradores que a organização tinha antes da alteração, exceto o próprio login (para uma remoção ou uma alteração de login: e o membro), cujo login é um endereço de e-mail: quem, quando, com quais grupos (ou qual dispositivo para onde), quem o adicionou, o motivo, se houver, o que isso permite ver, e links para a lista de membros e o log de auditoria. Os links usam `[signup] public_url`, ou então `[api] base_url`; sem nenhum dos dois, o e-mail cita as páginas. Ele é enviado por `[smtp]` e aparece no log de notificações da organização. Os avisos de uma mesma alteração (excluir um grupo com muitos membros, por exemplo) saem como um único e-mail para cada destinatário, listando todos.
* **Log de auditoria:** uma entrada `organization.operator_access` (`join`, `add`, `invite`, `update`, `operator`, `export`, `remove` ou `sign_in`) no próprio log de auditoria da organização, registrada por quem fez a alteração (o operador, ou o login que aceitou um convite), com os grupos, o motivo, quem convidou e para quem é o e-mail. Ela é gravada antes de o e-mail sair e não diz se ele chegou; o log de notificações diz. Uma movimentação tem as suas próprias entradas (`client.move`) nas duas organizações.
* **Lista de membros:** `GET /api/v1/users` marca um membro que é operador com `"operator": true` e um membro que a API do operador adicionou com `"added_by_operator": true`; a interface mostra **Operador da plataforma** ou **Adicionado por um operador**. `"operator_notice": true` diz que um aviso sobre o membro foi para outros administradores com endereço de e-mail; a interface só diz que os administradores recebem e-mail nesse caso (não para o primeiro administrador de uma nova organização, nem para membros de antes de o servidor ter esses avisos). Somente os membros da própria organização são marcados; nenhuma lista de operadores é mostrada. Se as marcas não puderem ser lidas, a lista vem sem elas.

O aviso é gravado pelo banco de dados na mesma transação que a alteração, então toda forma de entrada (API, console, CLI, convites, alterações de grupo, movimentações, remoções) gera um (uma exportação o grava antes de ser entregue), e um operador que sai de novo não o desfaz. Se foi a API do operador que fez uma alteração só se sabe pela transação dela, nunca pelo que um login ou um convite indica (os convites de antes da atualização cujo autor aparece como `operator:…` contam como da API do operador). Cada nó de API envia os avisos pendentes a cada poucos segundos; um aviso criado enquanto nenhum nó estava rodando, ou perdido em um reinício, é enviado quando um nó rodar. O e-mail sai **pelo menos uma vez**: um nó que para entre entregá-lo ao `[smtp]` e registrar isso pode fazê-lo sair de novo. Uma falha que o servidor de e-mail certamente recusou (sem conexão, uma recusa temporária) é tentada de novo, até 6 envios em cerca de 9 horas, contando os envios que se perderam; qualquer outra falha é registrada na hora como falha, já que enviar de novo poderia entregá-lo duas vezes. Quando a entrada do log de auditoria não pode ser gravada ou o log de notificações não pode ser lido, isso também conta como uma tentativa, com um erro no log do servidor, então todo aviso chega a um fim. A alteração nunca espera pelo e-mail, e nada desativa o e-mail.

Sem um `[smtp]` utilizável, ninguém recebe e-mail: o servidor registra isso na inicialização e para cada aviso, e a resposta ao operador diz isso (`access_notice.email` = `no_mail`). Uma organização sem outro administrador com login de e-mail recebe somente a entrada do log de auditoria (`no_recipients`). Os servidores independentes não têm operadores e nada disso.

#### Administradores que um operador afastou {#administrators-an-operator-pushed-out}

Um operador poderia remover, rebaixar ou renomear os administradores antes de fazer outra coisa, para que ninguém que fosse se opor ficasse sabendo. Por isso, os administradores que um operador removeu, de quem tirou **Administradores** ou que renomeou nos últimos 30 dias (um renomeado, no endereço que tinha antes da primeira renomeação; um rebaixado e depois renomeado também conta) continuam recebendo os avisos da organização enquanto não restar nenhum **administrador independente**. Um administrador independente é um administrador atual com login de e-mail que não é operador, que nenhum operador jamais adicionou ou renomeou, e que já era administrador quando o primeiro desses administradores foi afastado.

Enquanto restar um administrador independente, os afastados não ficam sabendo do que vem depois: uma organização pode pedir a um operador que remova um ex-funcionário, que não deveria continuar recebendo os e-mails dela. O e-mail sobre a sua própria remoção, rebaixamento ou renomeação ainda vai para eles.

O que alguém faz enquanto está conectado como outra conta que um operador adicionou (uma conta de administrador que o operador controla, por exemplo) não é tratado como alteração do operador: somente a própria conta do operador é. A adição dessa conta é comunicada, e a lista de membros a marca como **Adicionado por um operador**.

**Durante uma atualização.** Até que todos os nós estejam nesta versão, os operadores não devem mover dispositivos, baixar exportações nem adicionar ou remover administradores: um nó em uma versão mais antiga que recebe uma requisição assim não grava nenhum aviso de movimentação ou de exportação e não marca a alteração como da API do operador, então ela não é comunicada. As entradas de operadores são comunicadas qualquer que seja o nó que as receba (o banco de dados grava esses avisos).

**Avisos retidos por muito tempo.** Os nós em uma versão sem este recurso não enviam avisos (o banco de dados continua gravando-os). Depois de um downgrade e de uma nova atualização, ou de nós que ficaram todos fora do ar por muito tempo, os avisos com mais de 7 dias quando um nó os trata pela primeira vez recebem cada um a sua entrada no log de auditoria, mas saem como um único e-mail de resumo por organização em vez de um cada, para quem for administrador nesse momento (e para os membros que esses avisos dizem ter sido removidos).

**O que isso não cobre.** Uma alteração do que um grupo existente pode fazer (`PUT /user-groups/{name}`: as permissões dele e as restrições de túneis ou comandos) não é comunicada, mesmo quando um operador a amplia; ela fica no log de auditoria como `auth.user.group` `update`. As configurações de login da organização inteira (`PUT /organization/sign-in`), as credenciais de dispositivo (`/clients-auth`) e os convites retirados também não são comunicados. Uma alteração de login feita em várias transações (como remover chaves SSH sem frase secreta antes de desvincular uma identidade) pode chegar em mais de um e-mail.

Quem opera os servidores ou o banco de dados consegue contornar isso: pode alterar o banco de dados diretamente, executar comandos `rportd` que gravam nele (`rportd user`, `rportd tenant`) ou alterar o código. Os avisos informam a uma organização o que acontece pelo produto, não o que alguém com esse acesso faz.

### Os operadores são avisados sobre novos operadores {#the-operators-are-told-of-new-operators}

Todos os operadores da plataforma recebem um e-mail quando um operador é adicionado, convidado, renomeado ou removido, qualquer que seja a forma: **Add operator** e **Remove operator** no console, a API do operador (`POST /api/v1/operator/organizations/_system/admins`, `DELETE /api/v1/operator/organizations/_system/admins/{username}`), a API de usuários dentro de `_system`, a aceitação de um convite e a linha de comando (`rportd org add-admin` / `remove-admin _system`, `rportd user --tenant _system`). Dar a um membro de `_system` o grupo **Administradores**, ou tirá-lo, também conta: somente os administradores de `_system` são operadores. Nada desativa isso.

* **Quem recebe o e-mail:** todos os operadores, exceto o que fez a alteração; o operador removido também. Uma alteração pela linha de comando é enviada a todos os operadores, já que não é de ninguém. O primeiro operador não avisa ninguém.
* **Uma renomeação** (a API de usuários dentro de `_system`, `PUT /users/{id}` com um novo `username`) é enviada aos outros operadores e aos dois endereços, o antigo e o novo. A conta mantém os poderes de operador com o novo login, mas não o vínculo com uma conta Google ou Microsoft: quem tiver o novo endereço vincula a sua na primeira vez que entrar, e a conta do dono antigo não entra mais. Uma senha da conta permanece com ela. Renomeado e renomeado de volta em uma mesma requisição: nenhum e-mail é enviado.
* **Um cadastro que assume a conta de um operador.** Uma conta cuja posse ninguém comprovou (um operador ou a linha de comando a criou, e o dono nunca entrou com Google ou Microsoft nem confirmou o endereço) pode ser assumida por quem se cadastrar com o endereço dela. A participação do operador vira então um convite que ele pode aceitar, e os operadores recebem um e-mail dizendo que isso aconteceu. A conta do último operador nunca é assumida: o cadastro recebe a resposta de que o endereço já tem uma conta.
* **Não por uma importação:** `rportd postgres import --tenant _system` é recusado; adicione operadores com `rportd org add-admin _system`.
* **O que ele diz:** quem, quem fez (o operador, ou "the server's command line" com o usuário do sistema que o executou), quando, o motivo, se houver, o que um operador pode fazer (em uma renomeação: também o login antigo) e como desfazer, com um link para a página **Operadores** (`[signup] public_url`, senão `[api] base_url`). Um convite gera um e-mail quando é feito e outro quando é aceito; reenviá-lo ou revogá-lo não.
* **Log de auditoria:** uma entrada `organization.operator_access` (`add`, `invite`, `sign_in` para uma renomeação, ou `remove`) no log de auditoria de `_system`, com o destinatário do e-mail, além da entrada própria da API do operador.

Funciona como os avisos aos administradores de uma organização: o banco de dados grava o aviso na transação da alteração, os nós de API o enviam pelo menos uma vez por `[smtp]` (aparece no log de notificações de `_system`) e, sem um `[smtp]` utilizável, ninguém recebe e-mail (o servidor registra isso, e as caixas de diálogo do console não dizem que os operadores recebem e-mail). Os servidores que enviam e-mail aos operadores informam a capacidade `operator_change_emails`.

**Durante uma atualização.** Os nós 0.37 ao lado desta versão não enviam esses e-mails; os nós desta versão enviam, inclusive para alterações feitas por um nó 0.37. Uma alteração na API de usuários de `_system` em um nó 0.37 não diz qual operador a fez: o e-mail informa isso e vai para todos os outros operadores. Com somente nós 0.37 rodando, os avisos esperam (e depois de 7 dias saem como um único resumo).

### Limites de dispositivos {#device-limits}

O limite de dispositivos de uma organização é o máximo de dispositivos que ela pode ter (ilimitado quando não definido). Ele conta os dispositivos que estão conectados ou que se conectaram dentro de `keep_disconnected_clients`, em todos os nós. A lista de dispositivos mostra esses, e também os dispositivos de entrada e de saída de túneis entre dispositivos que estão offline há mais tempo, que não são contados. Um dispositivo que a organização já tem sempre se reconecta; um novo é recusado quando o limite é atingido. Um dispositivo de túnel que ficou offline por mais tempo que `keep_disconnected_clients` conta como novo quando se conecta de novo: no limite, ele é recusado, inclusive um dispositivo de saída de reserva. O dispositivo registra `connection refused: the organization's limit of 10 clients is reached` e tenta de novo depois do seu `max_retry_interval`, mas não antes de um minuto. Com [planos de faturamento](/docs/self-hosting/payment-provider/), o limite segue o plano da organização.

### Portas públicas {#public-ports}

Os administradores de cada organização escolhem se ela tem [portas públicas](/docs/hosted/organizations/#public-ports): Desativado, Com uma lista de IPs ou Abertas a todos. Os operadores veem a escolha de cada organização no console, mas não podem alterá-la. `[public_ports] max` no `rportd.conf` limita o que as organizações podem escolher, e `new_organizations` é aquilo com que uma organização criada pelo `rportd org add`, pelo cadastro ou pelo console começa (`open`, a menos que você altere). Atualizar não muda nada: as organizações que já existiam mantêm Abertas a todos. Um `max` reduzido fecha, na próxima inicialização, os túneis que ele não permite mais. Veja [portas públicas](/docs/self-hosting/fine-tuning-the-server/#public-ports).

### Recursos ativados pelo operador {#operator-enabled-features}

Alguns recursos custam a vocês, os operadores, por organização: vocês guardam os dados deles no seu próprio bucket. Por
isso, vocês os ativam para cada organização, e as organizações podem solicitá-los. Servidor 0.45.0 ou mais recente. Há
dois:

| Recurso | O que é | Na API e no `procy operator` |
| --- | --- | --- |
| **Armazenamento do Procy** | [armazenamento compartilhado](/docs/remote-access/shared-storage/) no seu [bucket do armazenamento do Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), com um limite de tamanho por organização | `procy_storage`, `procy-storage` |
| **Gravações de áreas de trabalho** | [gravações de áreas de trabalho remotas](/docs/remote-access/session-recording/#remote-desktops), guardadas no seu armazenamento de gravações de áreas de trabalho | `desktop_recordings`, `desktop-recordings` |

Só um servidor com operadores da plataforma (um servidor Postgres com administradores em `_system`) funciona assim. Um
servidor independente, ou um sem operadores, tem todos os recursos ativados e nunca oferece solicitá-los. As
organizações que gravavam áreas de trabalho remotas quando o servidor foi atualizado para a 0.45 têm as gravações de
áreas de trabalho ativadas; as outras as solicitam. As gravações de terminais, e os recursos que não custam a vocês por
organização, não precisam de operador.

**Ativar ou desativar um recurso.** No console do operador, abra a aba **Settings** da organização: **Operator-enabled
features** tem uma chave para cada um e, para o armazenamento do Procy, o **Size limit** com **Save limit** (vazio: o
`procy_default_limit` do servidor) e o uso deste mês. Ou com [`procy operator`](/docs/api-and-cli/cli/#procy-operator):

```shell
procy operator org show example-org
procy operator org set example-org procy-storage on --limit 50GB
procy operator org set example-org desktop-recordings off
```

Os administradores da organização recebem um e-mail quando vocês ativam ou desativam um recurso. Desativar o
**armazenamento do Procy** encerra o acesso a ele na hora, e a pasta dele é excluída após 30 dias. Ativá-lo de novo
antes disso mantém a pasta se o armazenamento compartilhado da organização ainda estiver ativado no armazenamento do
Procy; uma pasta nunca é excluída enquanto a organização o usa. Alterar só o limite também vale na hora: a organização
passa a contar como cheia, ou deixa de contar, e os dispositivos dela são avisados. Um limite é de pelo menos 1 byte;
na API (`limit_bytes`), um valor menor é recusado com 400 `invalid`. Se uma alteração é salva, mas aplicá-la falha
(500 `not_applied` na API), ela continua salva, e as tarefas horárias do armazenamento do Procy a aplicam. Desativar
as **gravações de áreas de trabalho** não interrompe a gravação das áreas de trabalho que são gravadas agora. Os
administradores da organização podem desativar essa gravação, mas não mudá-la de outra forma.

**Solicitações.** Onde um recurso está desativado, os administradores da organização veem **Ativado pelos operadores do
Procy** e **Solicitar**, com uma mensagem opcional. Cada solicitação é enviada por e-mail aos operadores, em inglês, e
listada em **Feature requests** no console e pelo `procy operator requests`. Uma organização tem no máximo uma
solicitação em aberto por recurso e pode retirá-la. Ativar o recurso a aprova; **Decline** pede uma resposta, que os
administradores recebem por e-mail:

```shell
procy operator requests
procy operator requests --decline REQUEST-ID --answer "Please use your own bucket for now."
```

Toda alteração e solicitação fica no log de auditoria da organização e no dos operadores (`organization.feature` e
`operator.organization.feature`). O uso continua medido por recurso, quer vocês o cobrem ou não.

### Membros de várias organizações {#members-of-several-organizations}

Um login (normalmente um endereço de e-mail) é uma única **conta**, com uma senha, configurações de dois fatores e vínculos de login único (no máximo um por provedor), e pode ser **membro** de várias organizações, com os seus próprios grupos de usuários em cada uma. Os administradores de uma organização são os membros do grupo Administradores dela.

* **Entrar.** Um membro de várias organizações escolhe uma depois da senha (ou do login único), antes de qualquer código de 2FA. A interface mostra um seletor de organização; trocar não exige um novo 2FA.
* **Convidar.** Um administrador adiciona um membro na página **Usuários** (API: `POST /api/v1/organization/members`). Um novo login recebe uma conta na hora. Uma conta existente recebe um convite pendente, que o dono aceita ou recusa na página **Convites**.
* **Remover.** Remover um membro encerra as sessões e os tokens de API dele nesta organização; as outras participações dele permanecem.
* **Propriedade.** Para um membro de várias organizações, a senha, as configurações de 2FA e o nome de login pertencem ao dono: um administrador só pode alterar os grupos dele.
* **Os tokens de API** pertencem à organização em que foram criados. A autenticação HTTP básica com senha só funciona para o login de uma única organização.

`GET /api/v1/status` informa `capabilities.organizations: true` nos servidores com Postgres.

### Idiomas dos e-mails {#languages-of-the-emails}

Os e-mails para os clientes saem em inglês, alemão, francês, espanhol, português do Brasil, japonês ou italiano: cadastro e confirmação de e-mail, códigos de login, códigos de dois fatores, convites, solicitações de acesso, avisos de cobrança, avisos de exclusão e os avisos do que um operador da plataforma alterou em uma organização.

* **Um membro** os recebe no idioma escolhido no perfil dele (`language` nas preferências: `de`, `pt-BR`, ...; `auto` ou nenhum: o da organização).
* **O idioma da organização** é o idioma dos membros que não escolheram nenhum e dos endereços que não são de nenhum membro, como o endereço de cobrança. Os administradores o definem (API: `GET`/`PUT /api/v1/organization/language`, `{"language": "de"}`, `""` para inglês; auditado como `organization.language`). Um cadastro em outro idioma o torna o idioma da nova organização. Sem nenhum, inglês.
* **Um cadastro** fica no idioma da página de cadastro (ou no do navegador), inclusive pelo Google ou pela Microsoft.
* Os e-mails com vários destinatários saem uma vez por idioma.

Os e-mails para os operadores da plataforma, o log de auditoria, os logs do servidor e os erros da API continuam em inglês. Um servidor sem Postgres não tem idioma de organização: os membros que não escolheram nenhum recebem inglês.

## Cadastro por conta própria {#self-service-signup}

Com o `[signup]` ativado, os visitantes criam a sua própria organização e se tornam o primeiro administrador dela. Desativado por padrão; somente no Postgres. Desativá-lo fecha o cadastro sem mexer nas organizações existentes.

```toml
[signup]
  enabled = true
  public_url = "https://procy.example.com"   # a interface web para a qual apontam os links dos e-mails
  require_approval = true                    # reter os cadastros verificados para um operador
  # notify_email = "support@example.com"     # recebe "New signup waiting" quando um cadastro aguarda aprovação
  captcha = "turnstile"                      # ou "hcaptcha", ou "" (nenhum)
  captcha_secret_file = "/run/secrets/turnstile"
  captcha_site_key = "0x4AAAA..."            # público, entregue à interface
  blocked_domains_file = "/etc/rport/disposable-domains.txt"
  # allowed_domains_file = ""                # somente estes domínios (servidores privados)
  # check_mx = false                         # recusar domínios sem servidor de e-mail
  max_per_ip_per_day = 3                     # um valor negativo desativa um limite
  max_per_domain_per_day = 10
  max_per_email_per_day = 3
  # unlimited_domains = [...]               # sem limite por domínio (padrão: grandes provedores de e-mail compartilhados)
  # token_ttl = "24h"                        # por quanto tempo um link de verificação é válido
  # deletion_hold = "720h"                   # por quanto tempo uma organização excluída fica suspensa
  # mail = "smtp"                            # "log": somente registrar os e-mails e links (desenvolvimento)
  # email_notice = "Preview: features and plans may change."  # adicionado a todo e-mail de cadastro
```

Os e-mails passam pelo [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).

Como um cadastro funciona:

1. O visitante informa um endereço de e-mail e um nome de organização. O captcha, as listas de domínios e os limites diários (contados no banco de dados, então valem entre nós) são verificados, e depois um link de uso único é enviado por e-mail. A resposta é a mesma qualquer que seja o endereço, então o formulário não revela quem tem uma conta. Um link que o servidor de e-mail não aceitou por enquanto não conta para o limite por endereço de e-mail, somente para os limites por endereço IP e por domínio.
2. O visitante abre o link e escolhe uma senha. A organização é criada com um id formado a partir do nome dela e de um sufixo aleatório (`acme-corp-x7k2m9`), e o visitante se torna o administrador dela. Com o [faturamento](/docs/self-hosting/payment-provider/) ativado, ela começa no teste do arquivo de planos, ou no plano gratuito.
3. Com `require_approval`, o cadastro aguarda na fila **Signups** dos operadores. A fila mostra como o e-mail foi comprovado, se o domínio dele tem servidor de e-mail, se é um provedor de e-mail gratuito, e cadastros ou negações anteriores do mesmo e-mail ou domínio. Aprovar envia um e-mail de boas-vindas; negar envia o motivo do operador, se informado.

Com o [`[oidc]`](/docs/self-hosting/oidc/) ativado, a página de cadastro também oferece um botão por provedor, como **Continuar com Google** e **Continuar com Microsoft**: o e-mail que o provedor garante substitui o link enviado por e-mail (no Google, somente endereços do Gmail e do Google Workspace; na Microsoft, um domínio que o tenant verificou), e a conta entra com login único e não tem senha. A fila de cadastros mostra qual provedor comprovou o e-mail.

Cada passo é gravado no log de auditoria de `_system`. Os cadastros expiram depois de `token_ttl`; os verificados que aguardam aprovação, depois de 30 dias.

**Confirmação de e-mail.** O cadastro confirma o e-mail da conta. As contas que um administrador cria ao convidar um novo login começam sem confirmação, e os membros confirmam o endereço pelo perfil. Enquanto o `[signup]` estiver ativado, uma conta não confirmada não pode ser convidada para outras organizações nem aceitar convites, e um cadastro com o endereço dela a assume: comprovar a caixa de e-mail é a reivindicação mais forte sobre um login de e-mail.

### Sair {#leaving}

Os administradores de uma organização podem, na página **Organização** ou pela API:

* **Exportar** a configuração como JSON (`GET /api/v1/organization/export`): usuários e grupos, clientes e client groups, perfis de dispositivos, túneis salvos, agendamentos e itens da biblioteca. Sem senhas, segredos TOTP, tokens de API, credenciais de clientes, logins salvos para dispositivos ou valores do cofre.
* **Excluir** a organização (`POST /api/v1/organization/deletion`). Ela é suspensa na hora, os administradores dela recebem um e-mail com um link para cancelar e, depois de `deletion_hold`, ela é excluída com todos os seus dados; a chave do cofre dela é destruída e o id dela nunca mais é reutilizado. Um operador que reativa a organização durante esse período cancela a exclusão. Os operadores podem iniciar, cancelar ou acelerar exclusões no console.
