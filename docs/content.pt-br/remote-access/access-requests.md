---
title: "Solicitações de acesso e aprovação"
weight: 13
slug: access-requests
source_hash: a92503241853b4ccdab5af53b17a5666f65b6048c8002ba5260f56ec17419a4c
---
{{< toc >}}

As solicitações de acesso permitem que um local decida quando alguém pode acessar os seus dispositivos. Ative-as para um [grupo de dispositivos](/docs/devices/client-groups/) (um client group na API), indique o grupo de usuários cujos membros aprovam e, a partir daí, as pessoas que não são administradoras só acessam esses dispositivos enquanto alguém desse grupo tiver aprovado uma solicitação: por um tempo definido, por um motivo que elas informaram e com cada passo no log de auditoria.

Isso é adequado para dispositivos que um fornecedor ou uma equipe de suporte mantém, mas que pertencem ao local, por exemplo máquinas em uma fábrica ou em uma agência bancária: o fornecedor mantém a sua conta e os seus direitos habituais, e o local mantém a palavra final sobre quando eles são usados.

## Ativar para um grupo de dispositivos {#turn-it-on-for-a-client-group}

Os administradores abrem **Configurações → Grupos de dispositivos**, editam um grupo e definem **Exige aprovação** com:

- **Quem aprova**: o grupo de usuários cujos membros decidem as solicitações. Os administradores sempre podem decidi-las também. Deixe vazio, e somente os administradores decidem.
- **Aprovação mais longa**: o tempo máximo que uma aprovação pode conceder, de 5 minutos a 7 dias (4 horas, a menos que você altere).
- **Somente sessões gravadas** (opcional): as aprovações dos dispositivos do grupo permitem um terminal gravado no navegador, uma área de trabalho remota gravada no site, ou ambos, e nada mais. Veja [Somente terminal gravado](#recorded-terminal-only) e [Somente área de trabalho remota gravada](#recorded-remote-desktop-only).

Os grupos sem essa configuração se comportam exatamente como antes. Um dispositivo em vários grupos com a configuração precisa de aprovação uma única vez; vale a menor aprovação mais longa entre esses grupos, e somente alguém que esteja no grupo de aprovadores de todos eles (ou um administrador) pode decidir. Somente essas pessoas recebem o e-mail.

Somente os administradores veem quem são os aprovadores de um grupo e quem definiu a configuração; os demais veem quais grupos exigem aprovação e por quanto tempo, no máximo.

### Associar o grupo a algo que o dispositivo não pode alterar {#match-the-group-on-something-the-device-cant-change}

Os grupos de dispositivos associam dispositivos pelo que os próprios dispositivos informam sobre si (nome, nome do host, sistema operacional, endereços, versão do cliente) ou pelo que o Procy guarda (ID do cliente, credencial do dispositivo, tags e rótulos). O acesso ao dispositivo inteiro (um shell, comandos, uma aprovação para SSH ou área de trabalho remota) permite que alguém altere o que um dispositivo informa, por exemplo o nome do host. As tags e os rótulos são [guardados pelo Procy](/docs/devices/attributes/): o arquivo de atributos do dispositivo só os define na primeira conexão, e editá-lo depois não muda nada. Para um grupo que exige aprovação, **associe por IDs de cliente, credenciais de dispositivo, tags ou rótulos**, não por nome, nome do host, sistema operacional, endereços ou versão. O editor de grupos de dispositivos avisa quando um grupo que exige aprovação associa somente pelo que os dispositivos informam.

O Procy não deixa que uma alteração desse tipo tire um dispositivo do grupo. Depois que um dispositivo correspondeu a um grupo que exige aprovação, ele continua precisando de aprovação sob a configuração desse grupo, mesmo depois que o que ele informa não corresponder mais, até que um administrador o libere. Isso vale entre reconexões, reinícios do servidor e nós, para um dispositivo que estava offline quando mudou e para um dispositivo excluído que volta com o mesmo ID de cliente. O servidor registra a quais grupos um dispositivo corresponde quando ele se conecta, antes de abrir uma porta pública e a cada minuto, então um dispositivo que entra em um grupo e sai de novo entre duas dessas verificações também fica retido.

A credencial do dispositivo (o ID de autenticação do cliente) também retém. Alguém com root em um dispositivo retido poderia iniciar o cliente com um novo ID de cliente e as mesmas credenciais, como um dispositivo que não corresponde a nada, e um dispositivo reinstalado com um novo ID de cliente entra da mesma forma. Um dispositivo adicionado depois com a credencial de um dispositivo desse grupo fica retido até que um administrador o libere: todo ID de cliente que entra pela primeira vez com essa credencial depois que o dispositivo se tornou membro, a partir da primeira verificação. Uma credencial que outros dispositivos já usavam quando o dispositivo entrou não retém ninguém: o Procy não consegue diferenciar esses dispositivos. Dê a cada dispositivo de um grupo que exige aprovação uma credencial própria. **Adicionar dispositivo** no site faz isso: cria uma nova credencial para cada dispositivo. Uma credencial é compartilhada quando você instala com uma existente (**Instalar** em uma credencial em Credenciais de dispositivo), usa o `auth =` único da configuração do servidor (veja [autenticação de clientes](/docs/self-hosting/client-authentication/)) ou instala muitos dispositivos a partir de um script com uma única credencial. O editor de grupos de dispositivos lembra disso quando você ativa a aprovação. Vários dispositivos retidos por uma mesma credencial podem ser liberados juntos no editor de grupos de dispositivos.

A cada minuto, o servidor procura dispositivos que não correspondem mais a um grupo no qual estão retidos, ou que estão retidos por uma credencial. Ele registra cada um no log de auditoria (`client.access_request` `hold`, no máximo 10 entradas por dia por dispositivo e grupo, para um dispositivo que fica alternando) e envia um e-mail aos administradores: um e-mail por verificação listando os dispositivos, e cada dispositivo e grupo no máximo uma vez por dia. Os administradores veem esses dispositivos no editor de grupos de dispositivos e no cartão **Acesso** do dispositivo ("Não corresponde mais ao grupo e ainda precisa de aprovação"), com **Liberar**: depois disso, o dispositivo só precisa de aprovação sob o grupo enquanto corresponder a ele. A liberação é registrada como `release`. Um dispositivo que volta a corresponder ao grupo não precisa ser liberado.

O que os próprios administradores alteram tem efeito na hora, sem liberação, sempre que o Procy consegue diferenciar isso de uma alteração feita pelo dispositivo:

- **editar as regras do grupo**: um dispositivo que correspondia às regras antigas e não corresponde às novas sai do grupo. Um dispositivo que já tinha deixado de corresponder às regras antigas por conta própria continua retido;
- **tags e rótulos que um administrador altera no site ou pela API**: o dispositivo sai dos grupos aos quais correspondia antes da alteração e não corresponde depois;
- **desativar a configuração, ou excluir o grupo**: todos os dispositivos saem dele. Ativá-la de novo começa com os dispositivos que correspondem naquele momento.

As duas edições registram no log de auditoria, como `release`, os dispositivos que liberam. Qualquer outra coisa que faça um dispositivo deixar de corresponder, como um novo nome, nome do host ou endereço, conta como uma alteração feita pelo dispositivo.

Pelo próprio Procy, alguém que não é administrador não consegue alterar as tags ou os rótulos de um dispositivo para tirá-lo de um grupo que exige aprovação: o servidor recusa a alteração. A lista de grupos de usuários do próprio dispositivo, a credencial dele, os grupos de dispositivos e mover um dispositivo para outra organização são exclusivos dos administradores.

Um grupo que associa pelo estado de conexão continua exigindo aprovação para os seus dispositivos enquanto eles estão offline. As solicitações de acesso não se baseiam no estado de conexão, então um grupo cuja única regra é o estado de conexão cobre todos os dispositivos da organização: o editor de grupos de dispositivos avisa sobre isso.

Em um servidor com vários nós, atualize todos os nós e conceda à role de dispositivos o novo direito com `rportd migrate --grant-device-to` (veja [Postgres](/docs/self-hosting/postgres/#upgrades)) antes de ativar a configuração: até lá, o servidor se recusa a salvá-la, porque um nó que não consegue lê-la não a verificaria. O servidor percebe que o último nó foi atualizado em cerca de um minuto; os nós de uma versão anterior não verificam aprovações nem registram a quais grupos os dispositivos correspondem.

Os processos de dispositivos atendem os dispositivos de todas as organizações, então o direito da role de dispositivos recebe a organização como argumento: ele lê quais client groups de uma organização exigem aprovação e se um dispositivo está retido, e registra que um dispositivo corresponde a um grupo assim. Ele nunca lê solicitações ou aprovações, não encerra uma participação nem libera um dispositivo. Um processo de dispositivos comprometido poderia, no máximo, fazer com que dispositivos de outra organização exigissem aprovação, até que um administrador os liberasse.

## O que exige uma aprovação {#what-needs-an-approval}

Para uma pessoa que não é administradora, em um dispositivo que exige aprovação, o servidor verifica se há uma aprovação em vigor antes de cada um destes:

- sessões remotas no navegador (terminal, área de trabalho remota, VNC), unidades e o painel de arquivos;
- `procy connect` e tudo o que é construído sobre ele (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`);
- comandos, scripts e itens da biblioteca executados no dispositivo, e envios de arquivos para ele;
- as configurações de túneis do dispositivo e outras ações no dispositivo;
- os valores guardados no cofre para o dispositivo (as senhas dele): uma pessoa que não é administradora só os vê, altera ou adiciona com uma aprovação do dispositivo inteiro. Os valores sem dispositivo, e os de outros dispositivos, continuam como antes. Enquanto algum client group da organização exigir aprovação, os valores guardados para um dispositivo que não existe mais são exclusivos dos administradores, se o dispositivo estava retido em um grupo ou tinha uma solicitação; os de outros dispositivos continuam como antes.

As pessoas continuam vendo o dispositivo na lista e os detalhes dele, para que possam pedir acesso. Nada mais muda para elas: uma aprovação só abre o que os seus direitos habituais e o seu acesso a dispositivos já permitem; ela nunca acrescenta direitos.

Uma aprovação de um serviço permite que o seu titular entre nesse serviço, inclusive com uma senha salva para o dispositivo, mas não que salve uma senha ou aceite uma chave de host para o dispositivo: isso exige uma aprovação do dispositivo inteiro. Isso inclui a primeira chave de host (ou o primeiro certificado de área de trabalho remota) que o Procy vê para um serviço: uma aprovação de um serviço não pode confiar nela, então a sessão para e avisa. Peça a um administrador que se conecte ao dispositivo uma vez antes, para que o Procy conheça a chave, ou peça o dispositivo inteiro. Uma aprovação para SSH ou área de trabalho remota equivale, na prática, a acesso ao dispositivo inteiro, pois dá um shell ou uma área de trabalho no dispositivo.

Algumas coisas não conseguem verificar uma aprovação, então são recusadas em dispositivos que exigem uma:

- **Túneis públicos** (uma porta no servidor aberta a qualquer um na ACL dele, conectado ou não) ficam desativados para esses dispositivos, para todos, inclusive administradores, assim como os túneis pedidos pela configuração do próprio dispositivo. Ativar a configuração fecha os que já estão abertos (a resposta os lista), e o servidor fecha qualquer um que abra depois, em até um minuto, por exemplo quando um dispositivo entra no grupo. Cada um fica no log de auditoria como `client.tunnel` `delete`, com o motivo `access_requests`. Use `procy forward` ou `procy connect` no lugar, que verificam a aprovação em cada conexão.
- **Agendamentos** criados por pessoas que não são administradoras não podem ter esses dispositivos como alvo, e um agendamento que alcança um deles é recusado no momento em que seria executado e registra o motivo.

Os [túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) configurados pelos administradores continuam funcionando: eles são uma conexão permanente entre dois dispositivos, não o uso de uma pessoa. Mas quem alcança a entrada de um túnel alcança o serviço por trás de um dispositivo que exige aprovação sem pedir. Ativar a configuração lista esses túneis (`doors_into_devices`), e o Procy avisa sobre eles e quando você cria um novo. Revise-os. Um túnel com [failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices) aparece na lista quando qualquer um dos seus dispositivos de saída exige aprovação, inclusive um adicional (`exit_client_ids`).

Os administradores mantêm o acesso sem solicitação, exceto pelos túneis públicos.

## Somente terminal gravado {#recorded-terminal-only}

Uma aprovação pode ser para **somente um terminal gravado**. Com ela, a pessoa pode abrir o terminal do dispositivo no navegador, e nada mais no dispositivo: nada de painel de arquivos, comandos, scripts, itens da biblioteca, agendamentos, envios, unidades, área de trabalho remota ou VNC, `procy connect` (nem `procy ssh`, `procy scp`, `procy forward`, `procy mount`), túneis, valores do cofre do dispositivo, ver ou salvar uma senha, confiar em uma nova chave de host, ou o script que adiciona uma chave SSH. O terminal pode entrar com uma senha salva para o dispositivo, sem mostrá-la, ou com a chave SSH da própria pessoa, como qualquer terminal. Uma aprovação do dispositivo inteiro permite que o terminal gravado alcance qualquer servidor SSH que o dispositivo alcança e cuja chave de host um administrador já marcou como confiável para esse dispositivo; uma aprovação para um servidor SSH, somente esse servidor.

O terminal é sempre [gravado](/docs/remote-access/session-recording/), qualquer que seja a configuração de gravação da organização, inclusive quando ela é **Desativado**. Se a gravação não puder iniciar (o cofre está bloqueado, as gravações estão cheias, o armazenamento delas não responde), o terminal não inicia; se a gravação parar, o terminal termina. Uma gravação guarda o ID da aprovação, e a página da solicitação tem links para as gravações dela, para quem pode reproduzi-las.

Peça isso na página do dispositivo (**Solicitar acesso** e depois **Somente terminal gravado**), para o dispositivo inteiro ou para um servidor SSH. Um aprovador que recebe uma solicitação do dispositivo inteiro pode aprová-la como somente terminal gravado; nunca o contrário. Um grupo de dispositivos pode exigir isso (**Somente terminal gravado** na configuração dele): nesse caso, toda solicitação para os dispositivos dele é para um terminal gravado. As solicitações do dispositivo que estão aguardando ou em vigor nos dispositivos dele são reescritas como terminais gravados quando a configuração é salva, e em até um minuto para um dispositivo que entra no grupo depois; cada uma fica no log de auditoria como `narrow`, por `(procy-server)`, e a pessoa vê isso na página do dispositivo. Desativar a configuração de novo não as amplia: as pessoas pedem de novo. Um dispositivo em vários grupos precisa disso se um deles o exigir.

Quem tem uma aprovação do dispositivo e outra de um terminal gravado recebe a mais ampla, a menos que um grupo exija terminais gravados. Quando a aprovação mais ampla termina e só resta a gravada, um terminal aberto com a mais ampla termina (ele não estava sendo gravado); abra um novo.

Saiba o que isso faz e o que não faz. Isso limita as formas de entrar pelo Procy a um terminal gravado. Uma gravação mostra a tela, não tudo o que foi feito: alguém com um shell no dispositivo pode iniciar outros programas, manter coisas fora da tela ou abrir a sua própria via de acesso a partir do dispositivo, que o Procy não vê. O terminal no navegador passa pelo servidor Procy, que vê o que ele mostra: é assim que ele é gravado. Os administradores mantêm o acesso sem solicitação, como em todo o resto desta página.

Em um servidor com vários nós, as aprovações de um terminal gravado, e os grupos que as exigem, só podem ser usados quando todos os nós estiverem nesta versão: até lá, o servidor responde `409` (`ERR_CODE_NODES_UPDATING`), como para a própria configuração. Um nó de uma versão anterior lê uma aprovação de terminal gravado como nenhuma aprovação, inclusive uma que foi reescrita porque um grupo a exige, então voltar de versão nunca amplia uma aprovação. Uma versão anterior não conhece a própria configuração: nela, as novas solicitações do dispositivo voltam a ser do dispositivo inteiro. As aprovações de terminal gravado permanecem em um banco de dados Postgres, onde uma versão anterior as lê como nada; o downgrade do SQLite as exclui.

## Somente área de trabalho remota gravada {#recorded-remote-desktop-only}

Uma aprovação pode ser para **somente uma área de trabalho remota gravada**: a pessoa pode abrir a [área de trabalho remota](/docs/remote-access/remote-desktop/) do dispositivo no site, gravada, e nada mais no dispositivo. Isso exclui, como no caso de um terminal gravado, o terminal, os arquivos, comandos, scripts, agendamentos, envios, unidades, valores do cofre, túneis, `procy connect`, `procy rdp` e `procy forward`: essas conexões são criptografadas até o dispositivo, então o Procy não consegue gravá-las. O VNC também não é gravado: ele é recusado com uma mensagem que diz isso. A área de transferência fica desativada nos dois sentidos, já que não é gravada: nada é copiado para a área de trabalho nem colado a partir dela. O som funciona e não é gravado; unidades e impressão ficam desativadas. A área de trabalho pode entrar com uma senha salva para o dispositivo sem mostrá-la, ou com uma que a pessoa digita; confiar em um novo certificado fica a cargo de um administrador.

A área de trabalho é sempre [gravada](/docs/remote-access/session-recording/#remote-desktops), qualquer que seja a configuração da organização, inclusive quando ela é **Desativado**. Se a gravação não puder iniciar (o servidor não tem lugar para gravações de áreas de trabalho, o cofre está bloqueado, as gravações estão cheias), a área de trabalho não abre e a pessoa é informada do motivo antes de entrar; se a gravação parar, a área de trabalho termina. Ela também termina quando a aprovação termina.

Uma aprovação de **sessões gravadas** permite as duas coisas: um terminal gravado e uma área de trabalho remota gravada. Peça-a como **Somente terminal e área de trabalho gravados**. Duas aprovações de tipos diferentes para o mesmo dispositivo não somam mais do que cada uma: um terminal gravado e uma área de trabalho gravada permitem só esses dois, e nunca um túnel.

Um grupo de dispositivos permite **terminais gravados**, **áreas de trabalho remotas gravadas** ou **ambos** (a configuração **Somente sessões gravadas** dele). Nesse caso, uma solicitação para os dispositivos dele é desse tipo, ou de uma parte dele. Uma aprovação do dispositivo conta como uma desse tipo, e as solicitações do dispositivo que estão aguardando ou em vigor são reescritas para ele, como para os terminais gravados. Um dispositivo em vários grupos recebe o que todos eles permitem: um grupo de terminais gravados e um de áreas de trabalho gravadas, juntos, não permitem nada, e a página do dispositivo informa isso. Onde os grupos de um dispositivo não permitem nenhum terminal gravado, as aprovações de terminal gravado para ele terminam, e as solicitações delas são canceladas. Os grupos que exigiam terminais gravados antes desta versão continuam exigindo terminais gravados.

Áreas de trabalho e sessões gravadas só podem ser escolhidas onde podem funcionar agora: o servidor abre áreas de trabalho remotas, as grava (a gravação de áreas de trabalho não está desativada na configuração dele), tem um lugar funcional para guardá-las que todos os nós compartilham, e todos os nós estão nesta versão. Caso contrário, a opção fica esmaecida com o motivo, e a API responde `409` (`desktop_recording_unavailable`). Os agentes de IA não recebem nada de nenhuma aprovação gravada.

Um nó da versão 0.37 ou anterior lê as aprovações de uma área de trabalho gravada ou de sessões gravadas como nenhuma aprovação, e um grupo de áreas de trabalho gravadas, ou de ambos, como um grupo somente de terminais gravados. Para voltar de versão, veja [Postgres](/docs/self-hosting/postgres/#going-back-from-038-to-037) e [SQLite](/docs/self-hosting/quick-start/#going-back-from-038-to-037).

## Pedir acesso {#ask-for-access}

Na página do dispositivo, **Solicitar acesso** pede o dispositivo inteiro ou um serviço nele (um host e uma porta, como a porta da área de trabalho remota), ou um terminal gravado, uma área de trabalho remota gravada ou ambos, por um tempo de até a aprovação mais longa, com um motivo. Os aprovadores recebem um e-mail, se o servidor puder enviar e-mails (a seção `[smtp]` da configuração do servidor, veja [E-mail e mensagens de 2FA](/docs/self-hosting/2fa-messaging/)), e a solicitação aparece na página **Solicitações de acesso** deles.

Uma solicitação aberta por dispositivo e serviço de cada vez, no máximo 10 aguardando decisão e 30 por dia por pessoa. Uma solicitação que ninguém decide em 24 horas expira. O host do serviço precisa ser um nome de host ou um endereço IP. Escreva um nome de host com caracteres fora do ASCII na forma punycode (`xn--…`), como o DNS o registra. O e-mail não contém o motivo: os aprovadores o leem no Procy.

## Aprovar ou negar {#approve-or-deny}

Os aprovadores abrem a solicitação no Procy pelo navegador, conectados, e a aprovam ou negam. O e-mail só tem um link para a solicitação; ele não aprova nada sozinho, assim como um token de API, uma senha enviada com a solicitação ou uma sessão do `procy login`: decidir sempre exige alguém conectado no site. (Sessões anteriores a esta versão podem precisar entrar de novo.) Um aprovador pode conceder menos tempo do que o pedido, pode aprovar uma solicitação do dispositivo somente como terminal ou área de trabalho gravados (e uma de sessões gravadas como qualquer um dos dois), e pode adicionar um comentário que o solicitante vê. Ninguém pode aprovar a própria solicitação.

A aprovação vale a partir do momento em que é dada. Se, nesse momento, o solicitante não for mais um usuário, ou não tiver mais acesso ao dispositivo pelos seus grupos, ela não pode ser aprovada. Remover alguém depois encerra o acesso dessa pessoa na hora, com ou sem aprovação.

## Quando termina {#when-it-ends}

Uma aprovação termina:

- **no horário de término**: as sessões e as conexões do `procy connect` que ela abriu são fechadas nesse momento, em qualquer nó em que estejam. O horário é controlado pelo banco de dados, então vale mesmo quando um nó reinicia ou o relógio dele está um pouco errado;
- **quando um aprovador a revoga, ou o solicitante a encerra antes**: as sessões abertas são fechadas em até meio minuto;
- **quando a pessoa perde o acesso** de outras formas, como antes;
- **quando o usuário é excluído ou renomeado, ou o dispositivo é excluído ou movido para outra organização**: as solicitações são canceladas e as aprovações encerradas, para que um novo usuário com o mesmo nome, ou um dispositivo com o mesmo ID, comece sem nenhuma. O servidor também verifica a cada minuto se há solicitações e aprovações de dispositivos que não existem mais, por exemplo excluídos enquanto um nó estava fora do ar, e as encerra: somente quando o banco de dados diz que o dispositivo não existe, em duas verificações com pelo menos um minuto de intervalo. Uma verificação que falha não encerra nada.

Se o servidor não conseguir verificar uma aprovação no horário de término (o banco de dados não responde), a sessão ou conexão termina: ela não é mantida aberta com base em uma verificação que não consegue responder.

Um comando ou script iniciado enquanto a aprovação estava em vigor não é interrompido; ele roda até o seu próprio tempo limite.

## Quando a configuração não pode ser lida {#when-the-setting-cant-be-read}

Cada verificação lê as configurações de grupo da organização. Se o banco de dados não responder:

- com configurações lidas desde que o nó iniciou, ele decide pelas últimas que leu (e registra isso no log);
- sem nenhuma lida ainda, um dispositivo que não está em nenhum client group não pode exigir aprovação e é permitido; para um dispositivo em um grupo, a verificação falha como qualquer verificação que falha: as sessões tentam de novo, uma solicitação recebe a resposta `503` (`access_request_unknown`), e um túnel público pedido pela configuração do próprio dispositivo é pulado e tentado de novo a cada 30 segundos.

Um nó que ainda não leu nada também não conhece os dispositivos retidos em um grupo ao qual não correspondem mais: enquanto o banco de dados dele não responde, um dispositivo assim, que agora não está em nenhum client group, é permitido ali. Um nó lê as configurações na primeira verificação, então isso só acontece com um nó que iniciou enquanto o banco de dados dele estava fora do ar, e mesmo assim só para uma pessoa que ainda conseguisse entrar nele.

A cada minuto, o servidor também verifica de novo o que verificou quando a configuração foi ativada (todos os nós nesta versão, a role de dispositivos com a concessão), e registra um erro bem visível para cada organização com a configuração ativada enquanto isso não for verdade.

## Log de auditoria {#audit-log}

Cada passo fica no log de auditoria em `client.access_request`: `create`, `approve`, `deny`, `cancel`, `use` (a primeira vez que uma aprovação é usada), `end` (encerrada antes, por tempo, ou junto com o usuário ou o dispositivo) e `expire` (uma solicitação que ninguém decidiu). O que o servidor faz por conta própria é registrado com o nome `(procy-server)`. As alterações na configuração do grupo são registradas como `update` e `delete`. Um dispositivo que não corresponde mais a um grupo no qual está retido é registrado como `hold`, e a liberação dele como `release`, ambos com o ID `member:{group_id}/{client_id}`.

## API {#api}

| Método e caminho                                                   | O que faz                                                                               |
|--------------------------------------------------------------------|-----------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies`                             | os client groups que exigem aprovação (aprovadores e quem a definiu: somente administradores) |
| `PUT /api/v1/access-requests/policies/{group_id}`                  | ativar ou alterar (administradores): `closed_public_tunnels`, `doors_into_devices`      |
| `GET /api/v1/access-requests/doors`                                | túneis entre dispositivos que levam a dispositivos que exigem aprovação (administradores) |
| `DELETE /api/v1/access-requests/policies/{group_id}`               | desativar (administradores)                                                             |
| `GET /api/v1/access-requests/held`                                 | dispositivos que não correspondem mais a um grupo no qual estão retidos (administradores) |
| `POST /api/v1/access-requests/held/{group_id}/{client_id}/release` | liberar um dispositivo retido (administradores); `409` enquanto ele ainda corresponder ao grupo |
| `GET /api/v1/access-requests/devices`                              | os dispositivos que você pode ver e que exigem aprovação, e a sua aprovação             |
| `GET /api/v1/access-requests/kinds`                                | os tipos de aprovação que podem ser escolhidos agora, e por que não                     |
| `GET /api/v1/access-requests?state=pending`                        | as suas solicitações e as que você pode decidir (`pending`, `active`, `all`)            |
| `POST /api/v1/access-requests`                                     | pedir: `client_id`, `service` (`host`, `port`) e `kind` opcionais, `reason`, `minutes`  |
| `GET /api/v1/access-requests/{id}`                                 | uma solicitação                                                                         |
| `POST /api/v1/access-requests/{id}/approve`                        | aprovar, conectado: `minutes`, `comment`, `kind` (somente mais restrito) opcionais      |
| `POST /api/v1/access-requests/{id}/deny`                           | negar, conectado: `comment` opcional                                                    |
| `POST /api/v1/access-requests/{id}/end`                            | cancelar uma solicitação pendente, ou encerrar antes uma aprovação em vigor             |

Uma ação recusada recebe a resposta `403` com o código de erro `access_request_required`; solicitações demais recebem `429`. `kind` é `device` (o padrão), `recorded_terminal`, `recorded_desktop` ou `recorded_session` (ambos). O `recorded_terminal_only` de uma política exige sessões gravadas, e o `recorded_kind` dela diz quais (`recorded_terminal` quando vazio); um cliente que envia somente `recorded_terminal_only` mantém o tipo. As gravações de uma aprovação são listadas por `GET /api/v1/recordings?access_request_id={id}`.
