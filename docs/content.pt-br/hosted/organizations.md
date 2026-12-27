---
title: "Organizações e membros"
weight: 20
slug: organizations
source_hash: 0c818200273ff2d80a2348410ed3c6b4db64dbf5cac0cba668235725ffd0ec98
---
{{< toc >}}

No Procy hospedado, tudo o que você gerencia pertence a uma organização: os dispositivos, usuários, grupos, túneis, agendamentos,
scripts e o cofre dela. Esta página explica membros, funções, convites, como os membros entram e se a
organização tem portas públicas. Ela é para administradores de organizações no procy.sh. Um servidor auto-hospedado com
[vários tenants](/docs/self-hosting/multi-tenancy/) funciona da mesma forma.

## Organizações {#organizations}

Uma organização tem um nome e um ID. Você escolhe o nome ao se cadastrar. O ID é gerado a partir dele, por exemplo
`acme-k3x9`, e aparece no seletor de organizações. As organizações são totalmente separadas: um membro de uma não vê
nada de outra.

Uma conta (um login, normalmente o seu endereço de e-mail) pode pertencer a várias organizações. Se for o caso da sua, você escolhe a
organização ao entrar e pode trocar pelo seletor de organizações no topo da navegação.

## Membros e funções {#members-and-roles}

Os membros de uma organização ficam listados em **Configurações → Usuários**. O que cada membro pode fazer depende dos
**grupos de usuários** dele:

- **Administradores** podem fazer tudo na organização, em todos os dispositivos. Eles também gerenciam membros, faturamento,
  uso e as configurações da organização.
- Qualquer outro grupo concede só as permissões que você der a ele em **Configurações → Grupos de usuários**, nos dispositivos que você
  permitir que ele acesse.

O [modelo de permissões](/docs/hosted/permissions-model/) explica como grupos, permissões e acesso a dispositivos se
encaixam. Os grupos de um membro valem só para esta organização. Em outra organização, a mesma conta pode ter
grupos diferentes.

Para alterar os grupos de um membro, escolha **Editar** no menu de ações do membro. Para tirar alguém da organização,
escolha **Remover da organização**. A pessoa não consegue mais entrar nela, e as sessões e os tokens de API dela ali param de
funcionar. Se a conta pertencer a outras organizações, continua sendo membro delas.

Um membro que também pertence a outra organização é dono da própria senha, das configurações de dois fatores e do nome de login. Você
só pode alterar os grupos dele aqui. A lista marca esses membros com **Também em outras organizações**.

## Convidar um membro {#invite-a-member}

1. Abra **Configurações → Usuários** e escolha **Convidar membro**.
2. Digite o **E-mail ou login** da pessoa. Use o endereço de e-mail com que ela entra.
3. Escolha os grupos de usuários dela.
4. Escolha **Convidar**.

O que acontece em seguida depende de o endereço já ter ou não uma conta no Procy:

- **Endereço novo.** Uma conta é criada e vira membro na hora. Se a organização
  [exige SSO](#require-single-sign-on), a conta não tem senha: a pessoa entra com a
  conta Google ou Microsoft desse endereço. Caso contrário, a caixa de diálogo mostra uma senha de uso único. Repasse-a com segurança. Ela é mostrada
  só uma vez, e a pessoa precisa trocá-la no primeiro login. Se ela se perder, remova o membro e convide-o
  de novo.
- **Conta existente.** A pessoa recebe um convite. Ela vira membro quando o aceita. Até lá, ele fica
  listado em **Convites pendentes** na página Usuários, onde você pode retirá-lo.

O Procy envia um e-mail à pessoa quando o login é um endereço de e-mail: um membro novo recebe um e-mail "Você foi adicionado a …"
que explica como entrar (nunca uma senha), e uma conta existente recebe um e-mail "Convite para participar de …" com um
link para a página Convites dela. A caixa de diálogo informa se o e-mail foi enviado; se não foi, avise a pessoa você mesmo.

### Aceitar um convite {#accept-an-invitation}

Se outra organização convidar você, um link **Convites** aparece no seu menu de usuário. Na página Convites,
escolha **Aceitar** ou **Recusar**. Aceitar torna você membro com os grupos do convite. A sua senha e as
configurações de dois fatores continuam as mesmas. Depois, você passa para a nova organização pelo seletor de organizações.

Para aceitar um convite, o endereço de e-mail da sua conta precisa estar confirmado. Se não estiver, a página Convites e o seu
**Perfil** mostram como confirmá-lo. Entrar com Google ou Microsoft também o confirma.

## Como os membros entram {#how-members-sign-in}

As organizações criadas pelo cadastro no procy.sh exigem SSO desde o início (veja
[abaixo](#require-single-sign-on)), então os membros delas sempre entram com Google ou Microsoft. Nas outras
organizações, os membros podem entrar com senha, com Google ou Microsoft, ou ambos. Uma conta Google ou Microsoft
é vinculada a um login na primeira vez que alguém entra com ela usando o endereço de e-mail do login. A lista Usuários mostra
quais estão vinculadas, por exemplo **Vinculado: Google** ou **Vinculado: Google e Microsoft**.

Um login pode ter uma conta Google e uma conta Microsoft: as duas são formas de entrar como o mesmo usuário, e qualquer uma
funciona. Um membro adiciona a outra em **Configurações → Perfil → Formas de entrar**. O Procy mostra qual conta
adicionaria e a qual login antes de vincular qualquer coisa, e pede confirmação quando o endereço da conta não é o
login. Uma conta que já entra como outro usuário não pode ser adicionada.

Cada membro escolhe como entra em **Configurações → Perfil → Como você entra**: **Senha e SSO**,
**Somente senha** ou **Somente SSO**. "Somente SSO" fica disponível assim que uma conta Google ou
Microsoft está vinculada. Os administradores também podem definir a forma de login de um membro ao editá-lo.

Se alguém vincular a conta errada, escolha **Formas de entrar** no menu de ações do membro e desvincule-a. O próximo
login dele com esse provedor vincula uma conta de novo. Isso também exclui as
[chaves SSH](/docs/remote-access/terminal/#who-can-use-a-key) do membro que não têm frase secreta, como acontece ao redefinir a senha.

O Procy não pede o próprio código de dois fatores depois de um login com Google ou Microsoft. O segundo fator do próprio provedor
protege esses logins: a verificação em duas etapas do Google ou a autenticação multifator da Microsoft. Os administradores do Google Workspace
e do Microsoft 365 podem impô-la para a organização deles.

### Exigir SSO {#require-single-sign-on}

Os administradores podem tornar o login com Google e Microsoft a única forma de entrar na organização. Esta é a configuração
recomendada: ninguém tem uma senha para perder ou reutilizar.

1. Abra **Configurações → Organização**.
2. Em **Login**, ative **Exigir login com Google ou Microsoft** e confirme.

A partir daí:

- Os membros entram com a conta Google ou Microsoft do endereço de e-mail deles. Senhas não funcionam nesta
  organização.
- As sessões abertas com senha terminam na hora, e membros que só têm senha não conseguem entrar até usarem Google ou
  Microsoft.
- Os novos membros que você convidar não recebem senha.
- Os [tokens de API](/docs/api-and-cli/api-authentication/) continuam funcionando.

A configuração pertence à organização. Se um membro também pertence a outra organização que permite senhas, ele
ainda pode usar a senha lá.

## Portas públicas {#public-ports}

Um [túnel de porta](/docs/remote-access/managing-tunnels/) é uma porta pública: qualquer pessoa na internet pode tentar se conectar a
ela, e só a lista de IPs dela mantém os outros do lado de fora. Ninguém na sua organização precisa de uma para usar o `procy` ou o site:
[`procy forward`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `procy rdp`, o terminal no navegador e a
área de trabalho remota passam todos por um login. Em **Configurações → Organização → Portas públicas** você escolhe se a sua
organização terá portas públicas:

| Portas públicas | O que significa |
| --- | --- |
| **Desativadas** | Nenhuma porta pública. As pessoas se conectam com o procy ou pelo site. |
| **Com uma lista de IPs** | Todo túnel precisa de uma lista de endereços, nenhum mais amplo que /8 (no IPv6, /32). |
| **Abertas a todos** | Como antes: um túnel pode ficar aberto a qualquer endereço. |

Todos os membros veem a configuração. Só os administradores podem alterá-la.

**As organizações que já existiam antes da configuração mantêm Abertas a todos** até um administrador mudar. As organizações
novas começam com **Desativadas**: as pessoas se conectam por um login. A página web de um dispositivo, como a página de
administração de um roteador, abre com `procy forward` no seu computador, e uma porta UDP ainda precisa de uma porta pública, então para esses casos um
administrador ativa as portas. Enquanto as portas estão ativadas, a página sugere desativá-las e avisa quando ninguém
abriu uma porta pública nos últimos 30 dias.

A configuração cobre todas as formas de abrir uma porta: o formulário de túnel, a API, `procy tunnel`, túneis salvos, uma lista de IPs alterada,
os túneis que um dispositivo abre sozinho (os `remotes` dele) e os túneis que ele recebe de volta ao se reconectar. Ela é verificada no
servidor que mantém o dispositivo, logo antes de a porta abrir. Um dispositivo sempre se conecta, qualquer que seja a configuração:
só os túneis recusados ficam de fora.

Uma lista de IPs permite por endereço. Todos cuja conexão vem de um endereço permitido entram. Quando o endereço NAT do seu
escritório está em uma lista, todos os computadores por trás dele também estão.

**Com as portas desativadas**, o site mostra o comando `procy` que funciona no lugar do formulário de túnel: `procy ssh NAME` para um
terminal em um dispositivo que não é Windows, `procy rdp NAME` para uma área de trabalho remota e para qualquer dispositivo Windows, e
`procy forward NAME PORT` para todo o resto. UDP não é possível sem uma porta pública.

### Restringir as portas públicas {#turning-public-ports-down}

Passar de Abertas a todos para Com uma lista de IPs, ou para Desativadas, primeiro mostra o que muda:

- **túneis abertos que serão fechados**, com o dispositivo, a porta, quem o abriu e as conexões abertas;
- **túneis salvos que não vão iniciar**;
- **dispositivos cujos próprios túneis** (`remotes`) não vão mais abrir;
- **pessoas e scripts que abriram portas públicas** nos últimos 30 dias, para você saber a quem avisar.

Os grupos sem nada dentro são omitidos. Quando você confirma, os túneis que deixam de ser permitidos fecham na hora, com
as conexões abertas; a [atividade dos túneis](/docs/remote-access/tunnel-activity/#why-a-connection-ended) mostra esses casos como
"Encerrada: as portas públicas foram restringidas". Os túneis salvos permanecem, marcados como impossibilitados de iniciar. Se algo mudou enquanto a
lista estava aberta, como um túnel novo, o Procy diz "Algo mudou desde que você abriu isto." e mostra a nova lista para
confirmar. Ampliar a configuração não precisa de confirmação e não abre nada sozinho.

O log de auditoria registra cada mudança: aplicação `organization.public_ports`, ação `update`, com a configuração antes e
depois e o número de túneis fechados. Cada túnel fechado tem a própria entrada, `client.tunnel` `delete`, com o motivo
`public_ports`.

Em um servidor auto-hospedado, o administrador dele pode permitir menos que Abertas a todos; as opções acima disso aparecem, mas
não podem ser escolhidas, com "Seu servidor permite no máximo …". Veja
[portas públicas no seu próprio servidor](/docs/self-hosting/fine-tuning-the-server/#public-ports).

Pela API, qualquer membro lê a configuração com `GET /api/v1/organization/public-ports`. Os administradores veem o que uma
mudança fecharia com `GET /api/v1/organization/public-ports/impact?mode=off` e a alteram com
`PUT /api/v1/organization/public-ports` e `{"mode": "off", "confirm": "<etag>"}`, onde `etag` vem do impacto.
Sem ele, uma mudança que fecha algo é respondida com `409` e `ERR_CODE_PUBLIC_PORTS_CONFIRM`, junto com o impacto.

## Mover um dispositivo para outra organização {#move-a-device-to-another-organization}

Se você pertence a várias organizações, pode mover um dispositivo de uma para outra, por exemplo de uma organização de teste
para a de produção. Você precisa ser **Administrador** das duas. Abra o dispositivo e escolha **Mover para
organização…**, ou use a ação na lista de dispositivos, e depois escolha a organização de destino.

O dispositivo continua funcionando sem nenhuma alteração no próprio dispositivo: a credencial dele vai junto, e ele se reconecta
sozinho na organização de destino. Um dispositivo conectado perde a conexão por um momento. Ele se reconecta em cerca de
meio minuto.

O que vai junto:

- o dispositivo, com o nome, as tags e os detalhes informados
- o login do cliente (ID do cliente e senha)
- os túneis armazenados

O que fica na organização antiga como histórico:

- resultados de comandos e scripts, agendamentos e histórico de tarefas
- dados de monitoramento, atividade dos túneis e histórico de conexões
- o uso até a mudança e o log de auditoria

As regras de acesso do dispositivo (os grupos de usuários que podem acessá-lo) são apagadas, porque citam os grupos da
organização antiga. Defina-as de novo no destino. Os grupos de dispositivos da organização antiga deixam de incluí-lo.
As [credenciais](/docs/remote-access/terminal/#credentials) salvas e as chaves de host SSH memorizadas são excluídas. Adicione as
credenciais de novo no destino.
Os logs de auditoria das duas organizações registram a mudança. Quando um operador da plataforma move o dispositivo, a entrada na
organização de destino não informa de qual organização ele veio.

A mudança é recusada quando:

- a organização de destino está suspensa ou atingiu o limite de dispositivos
- o destino já tem um dispositivo com o mesmo ID
- outros dispositivos entram com a mesma credencial. Uma credencial vai junto com um único dispositivo, então dê primeiro ao dispositivo
  uma credencial própria.

Os operadores da plataforma podem mover um dispositivo entre quaisquer duas organizações com a API de operador.

A chamada de API é `POST /api/v1/clients/{client_id}/move` com `{"organization": "<target id>"}`. Ela precisa de uma sessão de
login: tokens de API pertencem a uma única organização e não podem mover dispositivos.

## Operadores da plataforma {#platform-operators}

Os operadores da plataforma operam o serviço: no procy.sh, a equipe do Procy; em um servidor auto-hospedado, os operadores dele. Sem serem
membros da sua organização, eles veem **apenas metadados**, no console deles: o nome, o status, a quantidade e o limite de dispositivos,
o uso, os membros com os grupos e as formas de login, os nomes, versões, sistemas operacionais e o estado online dos dispositivos,
os convites pendentes e quem fez o quê no log de auditoria, sem o conteúdo. Desse jeito eles nunca veem o conteúdo dos dispositivos, a saída de
comandos, arquivos, valores do cofre, endereços de dispositivos nem tags. A única exceção é o
[armazenamento do Procy](/docs/remote-access/shared-storage/#security-and-privacy): os arquivos dele ficam em um bucket
que os operadores mantêm, e eles podem lê-los. Eles podem suspender ou reativar a organização, definir
o limite de dispositivos, exigir SSO, adicionar ou remover administradores, mover um dispositivo para outra organização e
baixar a exportação da organização (configuração sem as senhas das contas nem as credenciais armazenadas; scripts e
configurações ainda podem conter segredos que alguém digitou neles).

Para ajudar você com algo dentro da organização, um operador precisa se tornar membro dela, normalmente como
administrador. Aí ele vê e pode fazer tudo o que um administrador pode, inclusive gravações de terminal onde elas estiverem
ativadas. **Sempre que um operador ganha acesso aos dados ou dispositivos da sua organização, você é avisado:**

- quando um operador entra, aceita um convite (inclusive um dos seus), recebe mais grupos, ou um dos seus membros se torna
  operador;
- quando um operador adiciona qualquer pessoa à sua organização, operadora ou não, ou a convida: ao convidar e de novo quando
  ela aceita. Só o primeiro administrador de uma organização nova é adicionado sem avisar ninguém, já que ainda não há
  ninguém;
- quando um operador move um dos seus dispositivos para outra organização, move um dispositivo para a sua organização (o
  e-mail cita o dispositivo, não de onde ele veio) ou baixa a exportação da sua organização;
- quando um operador remove um dos seus administradores ou tira **Administradores** de um deles, também no site
  como membro da sua organização: esse administrador também recebe o e-mail;
- quando um operador que é membro adiciona, convida ou altera membros no site ou com os tokens de API da sua organização,
  assim como com as ferramentas de operador. A saída de um operador da sua organização não gera e-mail;
- quando um operador que é membro muda como um dos seus membros entra: renomeia o login, define uma nova
  senha, segundo fator ou forma de login, remove o segundo fator, desvincula o login com Google ou Microsoft,
  cria ou revoga o token de API de uma conta de serviço ou exclui a chave SSH dele. Esse membro também recebe o e-mail (um membro renomeado
  no primeiro e no novo endereço), que diz o que mudou, mas nunca a senha, o token ou a chave.

**Se um operador afastar os seus administradores.** Os administradores que um operador removeu, rebaixou ou renomeou nos últimos
30 dias (um renomeado no endereço que tinha antes) continuam recebendo esses e-mails enquanto você não tiver mais nenhum **administrador
independente**: um administrador atual com login por e-mail que não é operador, que nenhum operador jamais adicionou ou
renomeou e que já era administrador quando o primeiro deles foi afastado. Enquanto você tiver
um, os administradores afastados só recebem o e-mail sobre a própria remoção, rebaixamento ou renomeação, não o que
vem depois, para que você possa pedir a um operador que remova um ex-funcionário.

O que alguém faz enquanto está conectado com outra conta que um operador adicionou (uma que o próprio operador controla, por exemplo) não é tratado como
alteração do operador. A adição dessa conta gera e-mail, e **Configurações → Usuários** a marca como **Adicionado por um operador**.

Uma mudança no que um grupo pode fazer não gera e-mail, mesmo quando é um operador que a faz; ela fica no log de auditoria.

Todos os administradores que a organização já tinha, exceto a pessoa adicionada, recebem um e-mail (um só para todos os
avisos de uma mesma alteração): quem, quando, com quais
grupos (ou qual dispositivo foi para onde), o motivo que o operador informou, o que isso permite ver e onde revisar e
remover membros. O log de auditoria da organização registra isso (`organization.operator_access`, ou `client.move` para uma mudança de organização), e
**Configurações → Usuários** marca membros como **Operador da plataforma** ou **Adicionado por um operador** (e informa que
os administradores receberam e-mail só quando algum aviso foi enviado).

Isso acontece mesmo que o operador saia de novo logo em seguida, e os operadores não podem desativar. Se você não esperava por isso,
remova-o com **Remover da organização** e responda ao e-mail. O e-mail é enviado pelo menos uma vez; você não o recebe
se o servidor não consegue enviar e-mails, se a entrega falha definitivamente ou se a sua organização não tem nenhum administrador com
login por e-mail. O log de auditoria tem a entrada em todos os casos (uma mudança de organização nas entradas próprias dela). Enquanto o serviço está sendo atualizado,
há alguns minutos em que uma mudança de organização, uma exportação ou um administrador adicionado podem não ser avisados; os operadores são orientados a não
fazer essas coisas nesse período. Como qualquer pessoa que opera os servidores e o banco de dados, os operadores poderiam contornar isso fora do
produto; o e-mail informa o que acontece por meio dele.

## Exportar a sua organização {#export-your-organization}

Em **Configurações → Organização**, **Baixar exportação** entrega a configuração da organização em JSON: usuários e
os grupos deles, grupos de usuários, dispositivos, grupos de dispositivos, perfis de dispositivos, túneis armazenados, agendamentos e a biblioteca de scripts.

A exportação deixa de fora as senhas das contas e as credenciais armazenadas: senhas, segredos de dois fatores, tokens de API, credenciais
de dispositivos, chaves SSH e valores do cofre. Scripts e configurações ainda podem conter segredos que alguém digitou neles.
Cada exportação é registrada no log de auditoria da plataforma.

## Excluir a sua organização {#delete-your-organization}

Em **Configurações → Organização**, **Excluir esta organização** pede o ID da organização para confirmar. Então:

- A organização é suspensa na hora. Ninguém consegue entrar, e os dispositivos dela param de se conectar.
- O faturamento para, e qualquer assinatura é cancelada.
- Todo administrador com endereço de e-mail recebe um link para cancelar a exclusão em até 30 dias.
- Depois de 30 dias, tudo é excluído definitivamente, e a chave do cofre da organização é destruída. O ID nunca é
  reutilizado.
- Os arquivos no [armazenamento do Procy](/docs/remote-access/shared-storage/#when-the-organization-is-deleted) são
  excluídos 30 dias depois. Os arquivos nos seus próprios buckets do Google Cloud Storage nunca são excluídos pelo Procy.

Baixe uma exportação antes se quiser guardar a configuração. Para cancelar, use o link do e-mail antes da
data de exclusão.
