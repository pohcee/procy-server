---
title: "Novidades do Procy"
weight: 5
slug: whats-new
source_hash: 82585d8ed390b2e087ca8227098ca4934004b81926919f8e529c7662d18c1cd9
---
{{< toc >}}

As maiores mudanças do Procy, das mais recentes para as mais antigas. Cada uma leva à página com os detalhes. Clientes e dispositivos mais antigos continuam
funcionando com todas as mudanças listadas aqui: quando um recurso precisa de um cliente mais novo, isso é informado.

## Janeiro de 2027 {#january-2027}

### Conexões diretas: mais rápidas, e o Procy mostra onde funcionam (beta) {#direct-connections-faster-and-procy-shows-where-they-work-beta}

As [conexões diretas](/docs/devices/direct-connections/) são várias vezes mais rápidas a longas distâncias e quando pacotes se perdem,
e cerca de duas vezes mais rápidas em uma rede local rápida. Na lista de dispositivos e no mapa, um ícone diz quais dispositivos podem
se conectar diretamente. O Procy usa o que aprendeu para perder menos tempo quando não há caminho direto. Um **teste de velocidade**
compara os dois caminhos a partir do seu navegador.

Os túneis de páginas web agora podem passar pelo Procy quando não há caminho direto, criptografados de ponta a ponta, se você e o
aplicativo permitirem. E um aplicativo assim pode configurar os túneis dele sozinho: você o aprova uma vez, e não digita nenhuma chave.

Precisa do cliente do Procy 0.53.0 nos dispositivos, do `procy` 1.18.0 no seu computador, e do servidor 0.53.0 se você mesmo o hospeda.

## Dezembro de 2026 {#december-2026}

### Conexões diretas: túneis sem um servidor no meio (beta) {#direct-connections-tunnels-without-a-server-in-between-beta}

Os dados de um túnel agora podem ir direto entre as duas pontas, criptografados de uma à outra, sem passar pelo servidor do Procy.
O Procy só apresenta as duas pontas uma à outra. Isso funciona para túneis entre dispositivos, para `procy ssh`, `scp`, `rsync`,
`sshfs`, `rdp` e `forward`, e para um novo tipo de túnel: das páginas do seu próprio aplicativo web até um programa em um dispositivo.

Você escolhe isso para cada túnel e, no caso do `procy`, para a organização ou em um comando: pelo servidor, como sempre,
diretamente quando possível ou somente diretamente. Tudo é configurado no Procy, e nada nos dispositivos. O mapa mostra as conexões
diretas como uma linha reta entre as duas pontas, e cada dispositivo pode ser verificado e testado a partir do seu navegador. A
maioria das redes não precisa de mudanças; nas outras, uma porta UDP pode ser encaminhada para o dispositivo. Nada muda até você
escolher isso.

Precisa do cliente do Procy 0.52.0 nos dispositivos, do `procy` 1.17.0 no seu computador e do servidor 0.52.0 se você mesmo o
hospeda. Veja [conexões diretas](/docs/devices/direct-connections/).

### Menos itens de menu e abas de dispositivo {#fewer-menu-items-and-device-tabs}

O que você usa em conjunto agora fica em um só lugar. No menu, **Comandos** reúne Executar, Agendamentos e a Biblioteca
de scripts; **Túneis**, os túneis e a atividade deles; **Auditoria**, o log de auditoria e as Gravações; e **Uso e
faturamento** é um único item. A página de um dispositivo tem 7 abas em vez de 12: **Arquivos** reúne o envio de arquivos,
Unidades e Armazenamento em nuvem; **Comandos** inclui também os Agendamentos; **Configurações** contém as credenciais e os
metadados do dispositivo; e **Visão geral** mostra o que a aba Inventário mostrava. O console do operador e a página
Configurações estão organizados da mesma forma. Links e favoritos antigos continuam funcionando.

### Backups: copiar os backups que os dispositivos fazem e manter um por semana (beta) {#backups-copy-the-backups-that-devices-make-and-keep-one-per-week-beta}

A nova seção **Backups** copia o backup mais recente que um dispositivo já faz em uma pasta, como um backup noturno,
para o seu próprio bucket do Google Cloud Storage, em um agendamento. O Procy espera até o backup terminar, verifica no
bucket se cada arquivo chegou, mantém por padrão um backup por semana durante 4 semanas (ou os últimos), e só exclui
backups que ele mesmo copiou. Nada é excluído enquanto o backup mais recente for menor que o normal, até um
administrador aceitá-lo. Os administradores recebem um e-mail quando os backups param de chegar. Os backups vão para um
local de armazenamento **só de adição**: os dispositivos podem adicionar arquivos ali, mas nunca alterar nem excluir um
arquivo. Um local agora também pode usar **a conta Google do Procy** em vez de uma chave: você dá a essa conta acesso ao
seu bucket e rotula o bucket com o id da sua organização. Os agendamentos agora podem ser executados no seu próprio fuso
horário, com `CRON_TZ=`. O Procy copia backups; ele não os cria. Isso requer o cliente Procy 0.50.0 nos dispositivos e
o servidor 0.50.0, se você mesmo o hospeda. Veja [backups](/docs/devices/backups/) e
[agendamentos](/docs/automation/schedules/#time-zones).

### Perfis de dispositivos: cópias e unidades na nuvem para cada dispositivo {#device-profiles-copies-and-cloud-drives-for-each-device}

Um [perfil de dispositivos](/docs/devices/device-profiles/#cloud-storage) agora pode dar a cada um dos seus dispositivos cópias para
o armazenamento em nuvem e unidades na nuvem: configuradas uma vez, para todos os dispositivos de um grupo e os que entram nele
depois. Cada dispositivo que grava recebe a própria pasta no local de armazenamento. Isso requer o servidor 0.49.0, se você mesmo
o hospeda, e o cliente Procy 0.44.0 nos dispositivos.

### Perfis de dispositivos: um túnel para cada dispositivo {#device-profiles-a-tunnel-for-each-device}

Um [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) agora pode dar a cada um dos seus dispositivos um túnel
entre dispositivos: de cada dispositivo até um serviço em outro lugar, ou de um lugar até um serviço em cada dispositivo ou
por trás dele. O Procy cria os túneis, dá a cada um o endereço e a porta dele, acompanha as alterações, e faz o mesmo para os
dispositivos que entram depois em um grupo. Isso requer o servidor 0.48.0, se você mesmo o hospeda, e o cliente Procy 0.46.0
nos dispositivos (0.47.0 para escutar no endereço de rede próprio de cada dispositivo).

### Perfis de dispositivos: configurações para muitos dispositivos de uma vez {#device-profiles-settings-for-many-devices-at-once}

A forma como os dispositivos são monitorados agora pode ser definida no Procy em vez do `rport.conf` de cada dispositivo. Um
**perfil de dispositivos** contém as configurações e diz para quais grupos e dispositivos ele vale; o Procy o envia a eles em
segundos, sem reiniciar nada, e também aos dispositivos que entram depois em um grupo. A nova aba **Configurações** de um
dispositivo mostra cada valor e de onde ele vem, e os administradores podem definir algo diferente só para esse dispositivo. Os
perfis também podem medir a placa de rede com a rota padrão, seja qual for o nome dela em cada dispositivo. Isso requer o
cliente Procy 0.47.0 nos dispositivos e o servidor 0.47.0, se você mesmo o hospeda; os dispositivos com clientes mais antigos
continuam usando o arquivo deles. `settings_from_server = false` em `[client]` recusa configurações do servidor. Veja
[perfis de dispositivos](/docs/devices/device-profiles/).

### Túneis entre dispositivos configurados só no Procy {#tunnels-between-devices-are-set-up-in-procy-alone}

Criar ou alterar um túnel entre dispositivos não precisa mais de linhas no `rport.conf` nem de um reinício em nenhum dos
dois dispositivos: você o informa uma vez, e o Procy o configura nos dois dispositivos em segundos. Isso requer o
cliente Procy 0.46.0 nos dispositivos e o servidor 0.46.0, se você mesmo o hospeda. Os dispositivos com clientes mais
antigos continuam funcionando com as suas linhas, e ainda precisam delas para novos túneis. Um dispositivo que não aceita
comandos nem conexões do Procy também não recebe túneis entre dispositivos dele, e `from_server = false` em `[doors]`
fixa os túneis de um dispositivo no próprio arquivo dele. Veja [túneis entre
dispositivos](/docs/remote-access/tunnels-between-devices/).

### Armazenamento compartilhado para toda a organização (beta) {#shared-storage-for-the-whole-organization-beta}

Um só lugar de armazenamento para todos os locais físicos e pessoas de uma organização. Os dispositivos copiam pastas
para ele, cada um para a própria pasta, e as pessoas o abrem como unidade no próprio computador Windows ou Linux com
`procy mount shared`, em vez de mapear uma unidade em cada dispositivo. Os administradores dão a grupos de usuários
acesso somente leitura ou de leitura e escrita a pastas, veem quem o tem aberto e podem desconectar essas pessoas, e
restauram arquivos excluídos ou sobrescritos. Ele fica no seu próprio bucket do Google Cloud Storage ou no
**armazenamento do Procy**, uma pasta em um bucket que o Procy mantém, com limite de tamanho, para organizações sem conta
do Google Cloud; os operadores do Procy o ativam, e os administradores podem solicitá-lo. Como no armazenamento em
nuvem, os arquivos vão diretamente entre os dispositivos ou os computadores das pessoas e o Google, nunca passam pelo
Procy. Ele requer o servidor 0.45.0, se você mesmo o hospeda, e o `procy` 1.16.0. Veja [armazenamento
compartilhado](/docs/remote-access/shared-storage/).

### Recursos que os operadores ativam {#features-that-the-operators-turn-on}

Recursos que custam aos operadores por organização, o armazenamento do Procy e as gravações de áreas de trabalho
remotas, agora são ativados por eles para cada organização. As organizações que já gravam áreas de trabalho remotas
continuam gravando. Onde um recurso assim está desativado, os administradores veem **Ativado pelos operadores do Procy**
e podem solicitá-lo. Os operadores respondem no console ou com `procy operator`. Servidores auto-hospedados sem
operadores têm todos os recursos ativados. Veja [recursos ativados pelo
operador](/docs/self-hosting/multi-tenancy/#operator-enabled-features).

### Copiar pastas para o Google Cloud Storage e usar um bucket como unidade (beta) {#copy-folders-to-google-cloud-storage-and-use-a-bucket-as-a-drive-beta}

Os dispositivos agora podem copiar uma pasta, ou uma unidade compartilhada na rede deles, para um bucket do seu próprio Google
Cloud Storage: em um sentido, ou nos dois sentidos com exclusões, de forma agendada e, se quiser, dentro de um horário diário. Uma
primeira cópia grande não é problema: arquivos inalterados nunca são enviados de novo, envios interrompidos continuam de onde
pararam, e uma execução que excluiria muitos arquivos, ou tudo porque uma pasta ficou vazia de repente, para e pergunta antes.
As cópias só excluem arquivos que elas mesmas copiaram, e duas cópias ou unidades que gravam não podem compartilhar uma pasta
de um bucket. Um dispositivo também pode ter uma **unidade na nuvem**, uma letra de unidade ou pasta cujo conteúdo é um bucket,
com um cache local como o gcsfuse, para que os programas nele salvem na nuvem sem precisar ser alterados. O conteúdo dos arquivos
vai diretamente entre o seu dispositivo e o seu bucket do Google Cloud Storage; os servidores do Procy nunca o recebem.
Configure tudo em **Configurações → Armazenamento em nuvem** e na aba **Armazenamento em nuvem** do dispositivo. A página
Túneis agora mostra unidades mapeadas, unidades na nuvem e cópias no mapa e em uma lista **Unidades**. Requer o cliente Procy
0.44.0 no dispositivo (e o servidor 0.44.0, se você mesmo o hospeda); o `procy` 1.15.0 adiciona `procy storage`. Clientes mais
antigos continuam funcionando e não recebem o recurso. Veja [armazenamento em nuvem](/docs/remote-access/cloud-storage/) e
[o lado do dispositivo](/docs/devices/cloud-storage/).

### Conexões que sobrevivem a uma reinicialização {#connections-that-survive-a-restart}

`procy ssh`, `scp`, `rsync`, `rdp`, `forward` e `connect` agora continuam depois de uma breve interrupção: o servidor reinicia para uma
atualização, o dispositivo se reconecta ou o seu computador muda de rede. O shell continua sendo o mesmo e uma cópia continua de onde
parou. O dispositivo mantém a conexão aberta por 90 segundos, o que as configurações dele podem alterar ou desativar. A cada vez,
o seu acesso é verificado de novo, como em uma nova conexão. É preciso ter o `procy` 1.13.0 e o cliente Procy 0.42.0 no dispositivo, ou
versões mais novas; com versões anteriores, as conexões funcionam como antes. Unidades, terminais e áreas de trabalho no site e túneis entre
dispositivos ainda não continuam. Veja [conexões que continuam depois de uma
interrupção](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).

### O procy tenta de novo sozinho {#procy-tries-again-by-itself}

Quando o servidor ou o dispositivo some por um momento, o `procy` 1.13.0 espera até um minuto em vez de falhar, e o
`procy forward` continua escutando. Um shell perdido é aberto de novo como um novo shell, e uma cópia recomeça. Um comando nunca é
executado uma segunda vez. Isso funciona com qualquer servidor e dispositivo. Veja [quando o servidor ou o dispositivo some
por um momento](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).

### Os túneis voltam em um cluster {#tunnels-come-back-on-a-cluster}

Em um cluster, um túnel aberto no site ou pela API agora volta quando o dispositivo se reconecta depois que um processo
do dispositivo reiniciou, por exemplo durante uma atualização, ou quando o dispositivo passa para outro nó. Antes, era preciso
abri-lo de novo. Ele mantém a porta sempre que possível e é verificado de novo como se fosse aberto agora: um túnel que foi fechado,
expirou ou que as portas públicas da organização não permitem mais continua fechado. Veja [quando o dispositivo
se reconecta](/docs/remote-access/managing-tunnels/#when-the-device-reconnects).

### O Procy no seu idioma {#procy-in-your-language}

O site, o login, o portal e os controles dos visualizadores agora também estão disponíveis em alemão, francês, espanhol, português
do Brasil, japonês e italiano. O Procy abre no idioma do seu navegador; escolha outro na página de login
ou em **Perfil**, e a escolha acompanha você nos seus outros navegadores. Esta documentação está nos
mesmos idiomas, exceto a referência da API. A linha de comando e os programas nos seus dispositivos continuam em inglês.

Os e-mails do Procy também acompanham: códigos de cadastro, de login e de dois fatores, convites, solicitações de acesso, avisos de faturamento e de
exclusão. Cada membro recebe o idioma do próprio perfil; os administradores definem o idioma da organização para todos os
demais, e um cadastro feito em outro idioma começa com ele. Veja [idiomas dos
e-mails](/docs/self-hosting/multi-tenancy/#languages-of-the-emails).

### Veja quem pode acessar um dispositivo e conceda acesso em dois cliques {#see-who-can-reach-a-device-and-give-access-in-two-clicks}

A aba Visão geral de cada dispositivo tem um cartão **Acesso**: quem pode acessar o dispositivo e por quê (administradores, grupos de usuários
por meio de um grupo de dispositivos ou a lista própria do dispositivo), com **Conceder acesso** para adicionar um grupo de usuários à lista própria do dispositivo.
O cartão **Grupos de dispositivos** mostra por que o dispositivo está em cada grupo e permite que administradores o adicionem a
grupos de dispositivos escolhidos ou o removam deles. Quem não é administrador vê como chega até ele. Veja
[Quem pode acessar um dispositivo](/docs/devices/who-can-reach-a-device/).

### Grupos de dispositivos e grupos de usuários, editados onde você os procuraria {#device-groups-and-user-groups-edited-where-youd-look-for-them}

Os grupos de clientes agora se chamam **Grupos de dispositivos** no site (a API mantém "client groups"). O editor de um grupo
escolhe dispositivos um a um, por tag ou por regras, incluindo a nova regra de rótulo, e mostra uma prévia dos dispositivos que correspondem
antes de você salvar. A página do grupo de usuários mostra e altera os membros, as permissões e os grupos de dispositivos que ele pode acessar.
Excluir um grupo de usuários o remove de todos os grupos de dispositivos e dispositivos. **Client access** agora se chama **Credenciais de dispositivo**.
Veja [Grupos de dispositivos](/docs/devices/client-groups/).

### Tags e rótulos são mantidos pelo Procy {#tags-and-labels-are-kept-by-procy}

Você pode alterar as tags e os rótulos de um dispositivo enquanto ele está offline. O arquivo de atributos de um dispositivo agora só define as tags e
os rótulos na primeira conexão; depois disso, o Procy os mantém, e alterar o arquivo no dispositivo não os altera mais.
Seus dispositivos não precisam de atualização. Veja [Tags e rótulos](/docs/devices/attributes/).

### O procy ssh entra com as suas chaves SSH guardadas no Procy {#procy-ssh-signs-in-with-your-ssh-keys-in-procy}

`procy ssh`, `procy scp` e `procy rsync` podem entrar com uma chave SSH que você guarda no Procy, então um computador não precisa de cópia da
chave privada. Ative **Usar com procy ssh** para a chave: chaves geradas vêm com isso ativado, chaves importadas vêm desativadas. A
chave fica no servidor, que só assina um login em um dispositivo ao qual você pode se conectar naquele momento e registra cada
assinatura no log de auditoria. É preciso ter o `procy` 1.12.0 ou mais novo, com login feito por `procy login`; tokens de API não podem usar as suas
chaves. Seus dispositivos não precisam de atualização. Veja [Usar com procy ssh](/docs/remote-access/terminal/#use-with-procy-ssh).

### Gravações de áreas de trabalho remotas {#recordings-of-remote-desktops}

Uma organização pode gravar as áreas de trabalho remotas abertas no site e reproduzi-las ali, como já faz com terminais: desativado,
quando possível ou obrigatório. Uma gravação guarda imagens da tela, cerca de uma por segundo, e o ponteiro; as teclas digitadas,
a área de transferência e o som não são gravados. A pessoa vê que a área de trabalho está sendo gravada. As gravações são criptografadas
com a chave própria da organização e excluídas depois do prazo que você definir. O recurso fica desativado até um administrador ativá-lo, e
seus dispositivos não precisam de atualização. Conexões com `procy rdp`, túneis e VNC não são gravados. Veja
[Gravação de áreas de trabalho remotas](/docs/remote-access/session-recording/#remote-desktops).

### Aprovações para uma área de trabalho remota gravada {#approvals-for-a-recorded-remote-desktop}

Uma aprovação agora pode valer para uma área de trabalho remota gravada no site, ou para um terminal gravado e uma
área de trabalho gravada. A área de trabalho é sempre gravada, mesmo onde a organização não grava áreas de trabalho, e termina quando a
gravação para ou a aprovação acaba. A área de transferência fica desativada nos dois sentidos, já que não é gravada. Nada mais abre junto
com ela: nem túnel, nem VNC, nem `procy rdp`. Um grupo de clientes pode permitir
terminais gravados, áreas de trabalho gravadas ou ambos. Veja [Somente área de trabalho remota
gravada](/docs/remote-access/access-requests/#recorded-remote-desktop-only).

### Operadores são avisados sobre novos operadores {#operators-are-told-of-new-operators}

Quando um operador da plataforma é adicionado, convidado, renomeado ou removido, no site, pela API ou na linha de comando
do servidor, todos os outros operadores recebem um e-mail: quem fez, com quem, quando e como desfazer. O operador removido
também é avisado, e um renomeado nos dois endereços. Isso não pode ser desativado. Um cadastro nunca assume a conta do último operador.
Veja [os operadores são avisados sobre novos
operadores](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

O **Out** da visão geral do operador e o tráfego de cada servidor agora contam terminais, áreas de trabalho e unidades no
site uma vez em vez de duas. Os números de antes da atualização continuam como estavam.

### Operadores veem quanto custa cada organização {#operators-see-what-each-organization-costs}

A visão geral do operador estima o custo mensal de cada organização a partir do tráfego e do armazenamento, gravações incluídas,
com os preços que você definir, e exporta a estimativa como arquivo CSV. Veja [Estimativas de custo para
operadores](/docs/self-hosting/payment-provider/#cost-estimates-for-operators).

### Google e Microsoft, lado a lado {#google-and-microsoft-side-by-side}

Tudo o que você pode fazer com uma conta Google pode fazer com uma conta Microsoft corporativa ou de estudante: cadastrar-se, entrar, aceitar
um convite e operar um servidor como operador da plataforma. O seu perfil lista as suas **Formas de entrar**, onde você pode adicionar uma
segunda conta que abre o mesmo usuário do Procy. Contas Microsoft pessoais não são aceitas. Os operadores agora adicionam e removem
outros operadores no site. Veja [Entrar com Google ou Microsoft](/docs/self-hosting/oidc/).

### Agentes de IA, dentro dos limites que você define {#ai-agents-within-limits-you-set}

Um agente de IA, como o Claude ou um assistente no seu editor, pode fazer algumas coisas escolhidas nos seus dispositivos e nada mais.
Um administrador publica scripts e requisições web para ele, em dispositivos escolhidos um a um. Chamadas arriscadas esperam a aprovação
de uma pessoa, toda chamada fica no log de auditoria e um único botão para todos os agentes. O recurso fica desativado até um administrador ativá-lo.
Veja [Agentes de IA](/docs/automation/agent-access/).

### Túneis entre dispositivos com failover {#tunnels-between-devices-can-fail-over}

Um túnel pode ter vários dispositivos de entrada e de saída. Quando um falha, as novas conexões passam por outro; as conexões que
estavam abertas por ele terminam, e o aplicativo precisa se conectar de novo. É preciso ter o cliente 0.36.0 ou mais novo nos
dispositivos do túnel. Veja [Failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices).

### Aprovações só para um terminal gravado {#approvals-for-a-recorded-terminal-only}

Para um grupo de clientes que exige aprovação, os administradores podem permitir apenas um terminal gravado no navegador: sem
gravação, sem sessão. Veja [Somente terminal gravado](/docs/remote-access/access-requests/#recorded-terminal-only).

### Solicitações de acesso: acesso aprovado e por tempo limitado {#access-requests-time-limited-approved-access}

Os administradores podem exigir aprovação para os dispositivos de um grupo de clientes. Quem não é administrador então solicita
acesso com um motivo, alguém do grupo de aprovadores libera por um tempo definido, e o acesso termina sozinho quando esse tempo
acaba. Isso vale para o site e para os comandos `procy`. As portas públicas ficam fechadas nesses dispositivos, e cada solicitação e
decisão fica no log de auditoria. Os túneis entre dispositivos configurados pelos administradores continuam funcionando.

Grupos sem essa configuração funcionam como antes. Veja [Solicitações de acesso](/docs/remote-access/access-requests/).

### Gravações de terminais no navegador {#recordings-of-browser-terminals}

Uma organização pode gravar os terminais que as pessoas abrem no site e reproduzi-los depois. O recurso fica desativado até um
administrador ativá-lo: **Gravar quando possível** ou **Obrigatória** (sem gravação, sem terminal). A pessoa vê que a
sessão está sendo gravada.

As gravações mostram o que estava na tela. Conexões pelo `procy` e por túneis são criptografadas até o dispositivo e não podem ser
gravadas. Veja [Gravação de terminais e áreas de trabalho remotas](/docs/remote-access/session-recording/).

### Você é avisado quando um operador recebe acesso {#you-are-told-when-an-operator-gets-access}

Quando um operador da plataforma (no procy.sh, as pessoas que o operam) entra na sua organização, adiciona ou remove um administrador,
move um dispositivo para dentro ou para fora dela ou baixa a exportação dela, os seus administradores recebem um e-mail. Os operadores não podem desativar isso. Veja
[Organizações](/docs/hosted/organizations/).

### Vários provedores de login em um servidor {#several-sign-in-providers-on-one-server}

Um servidor auto-hospedado pode oferecer mais de um provedor de login, por exemplo Google, Microsoft e o seu próprio, e uma
organização pode ter membros de cada um. Veja [Entrar com OpenID Connect](/docs/self-hosting/oidc/).

### Conexões pelo seu login, por padrão {#connections-through-your-sign-in-by-default}

Acessar um dispositivo não exige mais uma porta na internet. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`,
[`procy forward`](/docs/remote-access/connecting-with-procy/#forward-a-port) e `procy connect` passam pelo seu login
no Procy, apenas pela porta de saída 443, inclusive através de um proxy. O Procy verifica quem você é, a sua organização e o seu
acesso ao dispositivo em cada conexão.

- Com um dispositivo que tenha o cliente 0.31.0 ou mais novo, a conexão é criptografada do `procy` no seu computador até o
  dispositivo: os servidores do Procy repassam esse tráfego criptografado e não veem o conteúdo. Isso não se aplica ao terminal
  e à área de trabalho remota do site, às unidades nem aos túneis de porta. `--end-to-end` recusa qualquer outro tipo de conexão.
- A [atividade dos túneis](/docs/remote-access/tunnel-activity/#person-and-encryption) mostra quem se conectou e se a
  conexão foi criptografada até o dispositivo.

Veja [Conectar com o procy](/docs/remote-access/connecting-with-procy/).

### Portas públicas: você escolhe por organização {#public-ports-your-choice-per-organization}

Um túnel de porta é uma porta pública: qualquer pessoa pode tentar se conectar a ela, e só a lista de IPs dela mantém os outros do lado de fora. Os administradores
agora escolhem em **Configurações → Organização → Portas públicas** se a organização terá portas públicas: **Desativadas**,
**Com uma lista de IPs** ou **Abertas a todos**.

- No procy.sh, **novas organizações começam com Desativadas**: as pessoas se conectam pelo login. As organizações que já existiam
  antes mantêm a configuração até um administrador alterá-la.
- Com as portas desativadas, o site mostra o comando `procy` que funciona no lugar do formulário de túnel.

Veja [Portas públicas](/docs/hosted/organizations/#public-ports).

### Os dispositivos decidem o que aceitam {#devices-decide-what-they-accept}

A configuração própria de um dispositivo pode recusar conexões que o servidor abre por ele ou conexões vindas de pessoas. O Procy respeita
isso e diz o motivo, e os comandos `procy` param sem tentar outro caminho. `procy status --switches` mostra o que um
computador permite: conectar-se para fora, aceitar conexões, ser gerenciado. Veja
[O que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts).

### Túneis entre dispositivos {#tunnels-between-devices}

A página Túneis agora tem dois tipos de túnel: **Para um dispositivo**, como antes, e **Entre dispositivos**. Um túnel entre
dispositivos permite que programas em um local acessem um serviço em outro, por exemplo terminais de um depósito acessando o servidor do ERP, por meio
dos clientes Procy dos dois lados. Os servidores do Procy repassam esse tráfego criptografado e não veem o conteúdo. Nada é aberto
na internet, e as configurações dos dois dispositivos precisam concordar.

Os túneis entre dispositivos vêm ativados por padrão com o cliente 0.34.0 ou mais novo, assim que a configuração de um dispositivo tem as
linhas de um túnel. Veja [Túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) e o
[exemplo prático](/docs/remote-access/tcp-tunnel/).

### Um único programa `procy` {#one-procy-program}

Todos os comandos `procy` agora são um só programa, no Linux, macOS, FreeBSD e Windows, com os mesmos nomes, opções e códigos de
saída de antes.

- Ele não precisa mais de `jq` nem de `curl`, e o instalador só instala outros pacotes quando você pede.
- Ele funciona através de proxies, inclusive SOCKS5 e proxies que inspecionam HTTPS.
- No Windows, o `procy.exe` tem todos os comandos, exceto `rsync` e `sshfs`. Área de trabalho remota, redirecionamento e unidades não
  precisam de SSH, nem no seu computador nem no dispositivo.
- `procy service` gerencia o cliente Procy do computador em que é executado: status, iniciar e parar, logs, atualização e
  remoção.

Veja [procy-cli](/docs/api-and-cli/cli/) e [procy em um dispositivo](/docs/devices/procy-on-a-device/).

### Unidades (beta) {#drives-beta}

`procy mount` mapeia uma pasta de um dispositivo, ou um compartilhamento do Windows que um dispositivo alcança, como uma unidade no seu próprio computador,
no Linux e no Windows. Nada precisa ser compartilhado com a internet. Veja [Unidades](/docs/remote-access/drives/).

### Mais confiável {#more-reliable}

- Um dispositivo conectado não aparece mais como offline depois que a conexão foi retomada (servidor 0.33.1).
- A ligação entre o servidor e os dispositivos está mais rápida (servidor 0.30.4).
- As credenciais dos dispositivos não aparecem mais na API nem nos logs (servidor 0.30.4).
