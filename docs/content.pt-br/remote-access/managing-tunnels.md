---
title: "Gerenciar túneis"
weight: 10
slug: managing-tunnels
source_hash: d7f6347659a872ed4c49bec2026ab74263aaedb1bd13dd21c199ebbbb18ff1eb
---
{{< toc >}}

Um túnel leva a uma porta atrás de um dispositivo, sem VPN e sem abrir nenhuma porta na rede do dispositivo. Há três tipos. Eles se diferenciam pelo ponto de partida:

| Túnel | Começa em | Leva a | Use quando |
| --- | --- | --- | --- |
| **Até um dispositivo** | uma porta no servidor Procy | uma porta no dispositivo ou atrás dele | você precisa de SSH, área de trabalho remota ou de uma página web de um dispositivo a partir de outro computador |
| **Entre dispositivos** (beta) | um endereço em um dispositivo | uma porta em um segundo dispositivo ou atrás dele | uma máquina sem o Procy precisa alcançar um serviço em outro lugar |
| **De páginas web** (beta) | o navegador de alguém que usa o seu aplicativo web | um programa em um dispositivo | o seu aplicativo usa dados guardados em um dispositivo |

Esta página trata dos túneis **até um dispositivo**: como criá-los, usá-los e fechá-los na interface web e pela API. Para os outros, veja [túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) e [túneis de páginas web](/docs/devices/direct-connections/#tunnels-from-web-pages). Todos funcionam no Procy hospedado e em servidores auto-hospedados.

![Túneis sob demanda: o dispositivo se conecta ao servidor e aguarda; você solicita um túnel; o servidor abre uma porta e avisa o dispositivo pela conexão existente; você se conecta a essa porta e chega à porta do dispositivo](/docs/images/procy-on-demand-tunnel.svg)

O dispositivo mantém uma conexão de saída com o servidor. Quando você pede um túnel, o servidor abre uma porta (a **porta do servidor**) e encaminha tudo o que chega nela, pela conexão do dispositivo, até uma porta no dispositivo (a **porta do dispositivo**). Nada fica aberto até você pedir, e os túneis se fecham sozinhos quando ficam ociosos.

{{< hint type=note >}}
**Sem porta no servidor:** o [`procy forward`](/docs/remote-access/connecting-with-procy/) e os comandos `procy ssh`, `scp`, `rsync`, `sshfs` e `rdp` alcançam a porta de um dispositivo por meio do seu login, pela porta 443, e não abrem nenhuma porta no servidor. Use um túnel de porta quando um programa em outro computador precisar se conectar, ou para UDP, e somente onde a sua organização permitir portas públicas.
{{< /hint >}}

A página **Túneis** lista todos os tipos. O **Mapa** dela mostra os seus dispositivos com os túneis deles. Os dados que vão
[diretamente](/docs/devices/direct-connections/), sem o servidor Procy, aparecem como uma linha reta entre as duas pontas. O
mapa, e a opção **Unidades** da lista, também mostram as [unidades mapeadas](/docs/remote-access/drives/) e as [unidades na nuvem e cópias](/docs/remote-access/cloud-storage/#the-tunnels-page)
de cada dispositivo.

Para criar túneis, o seu grupo de usuários precisa da permissão **tunnels** (veja [permissões](/docs/hosted/permissions-model/)), e você só vê os dispositivos aos quais tem acesso.

## Portas públicas na sua organização {#public-ports-in-your-organization}

Todo túnel até um dispositivo é uma porta pública: qualquer pessoa na internet pode tentar se conectar a ela, e somente a lista de IPs a mantém do lado de fora. Os túneis entre dispositivos não usam nenhuma porta no servidor, então nada disso se aplica a eles. Os administradores da sua organização escolhem o quanto disso é permitido, em **Configurações → Organização → Portas públicas** (veja [organizações](/docs/hosted/organizations/#public-ports)):

| Portas públicas | O que você pode abrir |
| --- | --- |
| **Desativado** | Nenhum túnel até dispositivos. Conecte-se com o [`procy`](/docs/remote-access/connecting-with-procy/) ou pelo site. |
| **Com uma lista de IPs** | Somente túneis com uma lista de IPs. Nenhuma entrada pode ser maior que /8 para IPv4 ou /32 para IPv6. |
| **Abertas a todos** | Túneis com ou sem lista de IPs, como antes. |

As organizações que existiam antes dessa configuração mantêm **Abertas a todos** até que um administrador a altere. Todos os membros veem a configuração na página Organização.

A configuração cobre todas as formas de abrir uma porta: o formulário de túnel, a API, o `procy tunnel`, os túneis salvos, uma lista de IPs alterada, os [túneis próprios](#tunnels-the-device-opens-itself) do dispositivo e os túneis que um dispositivo recupera ao se reconectar. Ela é verificada no servidor que mantém o dispositivo, logo antes de a porta abrir.

**Com as portas desativadas**, a aba **Túneis** de um dispositivo mostra o comando `procy` que funciona no lugar, com **Copiar**: `procy ssh NAME` para um terminal em um dispositivo que não é Windows, `procy rdp NAME` para uma área de trabalho remota e para qualquer dispositivo Windows, e `procy forward NAME PORT` para todo o resto. As páginas web dos dispositivos também precisam do `procy forward`, por enquanto. UDP não é possível sem uma porta pública: o `procy forward` transporta somente TCP.

**Com uma lista de IPs**, a lista permite por endereço. Todos cuja conexão vem de um endereço permitido entram: por exemplo, todos os computadores atrás do endereço de NAT de um escritório, quando esse endereço está na lista.

## Abrir um dispositivo no seu próprio aplicativo {#open-a-device-in-your-own-app}

Para SSH e área de trabalho remota, você não precisa configurar um túnel. O dispositivo precisa estar online.

* **SSH:** abra o menu ao lado de **Terminal** na página do dispositivo e escolha **Abrir no meu aplicativo SSH**.
* **Área de trabalho remota:** clique em **Área de trabalho remota** em um dispositivo Windows, ou escolha **Abrir no meu aplicativo de área de trabalho remota** no menu dele. Outros dispositivos têm essa opção no menu **...** quando têm uma credencial de área de trabalho remota salva.

As duas opções também estão no menu **...** da página do dispositivo e da lista de dispositivos, inclusive no celular.

A janela mostra primeiro o comando `procy` para o dispositivo, como `procy ssh web-01` ou `procy rdp office-pc`, para copiar em um terminal. Ele não precisa de nenhuma porta no servidor; **Instalar o procy** leva a [conectar-se com o procy](/docs/remote-access/connecting-with-procy/). Com as portas públicas desativadas, isso é tudo o que a janela mostra. Caso contrário, em **Sem o procy**, o Procy abre um túnel até o dispositivo que somente o seu endereço IP atual pode usar e passa o endereço e o nome de usuário salvo para o seu aplicativo: como um link `ssh://` e, para área de trabalho remota, como um arquivo `.rdp` ou um link `rdp://`, conforme a sua preferência. O túnel fecha após 5 minutos sem conexão. Se você já tiver um túnel adequado, ele é reutilizado; um túnel aberto a todos, ou somente a outros endereços, nunca é.

* **Se nenhum aplicativo abrir**, use o comando ou o endereço da janela, com **Copiar**. Um site não consegue ver quais aplicativos você tem.
* **O seu aplicativo pede a senha**, ou usa a sua própria chave SSH. O Procy não repassa senhas salvas.
* **A porta** é a que está salva com a [credencial](/docs/remote-access/terminal/#credentials) do dispositivo; senão, 22 para SSH e 3389 para área de trabalho remota. O nome de usuário é o da credencial. Se você o alterar na janela, este navegador o memoriza para o dispositivo.
* **Se o seu endereço IP mudar**, por exemplo do Wi-Fi para os dados móveis, abra de novo. Os túneis precisam de um endereço IPv4.

Para que o botão principal use o seu próprio aplicativo, defina **Configurações → Perfil → Preferências → Abrir sessões em**, separadamente para SSH e para área de trabalho remota. A configuração fica guardada no seu navegador.

{{< hint type=note >}}
As portas do servidor são reutilizadas para outros dispositivos. O seu cliente SSH pode então avisar que a chave de host de um endereço mudou, porque viu outro dispositivo ali. Remova a entrada antiga com `ssh-keygen -R '[<host>]:<port>'`. Se você receber o aviso para um túnel até o mesmo dispositivo de antes, descubra o motivo antes de continuar.
{{< /hint >}}

## Criar um túnel na interface web {#create-a-tunnel-in-the-web-interface}

Você pode começar pela página **Túneis** (escolha o dispositivo em **Novo túnel**) ou pela página de um dispositivo, aba **Túneis**, **Adicionar túnel**. As duas mostram o mesmo formulário.

1. **Serviço**: escolha o que você quer alcançar. A porta do dispositivo é preenchida para você:

   | Serviço | Porta do dispositivo |
   | --- | --- |
   | SSH | 22 |
   | RDP | 3389 |
   | VNC | 5900 |
   | HTTP | 80 |
   | HTTPS | 443 |
   | Outro | qualquer porta; escolha TCP, UDP ou TCP + UDP |
   | Encaminhamento | uma porta em *outro* host que o dispositivo alcança (veja [encaminhamento de serviço](#reach-other-hosts-through-a-device)) |

   Altere **Porta do dispositivo** se o serviço escutar em outra porta.
2. **Porta do servidor**: deixe **Porta livre aleatória**. O servidor escolhe uma porta livre da sua faixa de túneis.
3. **Permitido de**: quem pode se conectar à porta do servidor.
   * **Somente meu endereço IP atual** (padrão): somente o endereço público a partir do qual você está navegando.
   * **Faixa de rede específica**: uma lista separada por vírgulas de endereços IP ou faixas CIDR, por exemplo `198.51.100.0/24,203.0.113.7`. Somente IPv4 é suportado.
   * **Sem restrições (qualquer pessoa pode acessar)**: qualquer pessoa que descubra a porta pode alcançar o dispositivo. Você precisa marcar **Estou ciente do risco**. Evite isso para qualquer coisa sensível. Essa opção só existe quando as portas públicas da sua organização estão **Abertas a todos**.

   Quando uma lista de IPs é obrigatória, o formulário recusa uma entrada maior que /8, como `10.0.0.0/7`.
4. **Fechar automaticamente**:
   * **Após inatividade de *N* min** (ativado por padrão, 5 minutos): o túnel fecha quando nenhum dado passou por esse tempo. Desmarque para manter o túnel aberto enquanto estiver ocioso.
   * **Fechar após *h* h *m* min**: fecha o túnel após um tempo fixo, seja ele usado ou não (no máximo 31 dias).
5. Opcionalmente, marque **Salvar na biblioteca para reutilizar depois** e dê um nome. As configurações do túnel são salvas na aba **Túneis** do dispositivo, em **Túneis salvos e encaminhamento de serviço**.
6. Clique em **Criar túnel**.

Se o servidor não conseguir criar o túnel, o formulário avisa. As causas habituais são que nada está escutando na porta do dispositivo, que já existe um túnel para essa porta com a mesma lista de acesso, ou que as portas públicas da sua organização não o permitem.

Com as portas públicas desativadas, o formulário não aparece. A aba diz "As portas públicas estão desativadas nesta organização." e mostra o comando `procy` para o dispositivo.

{{< hint type=note >}}
O servidor verifica se a porta do dispositivo está escutando antes de abrir o túnel. Um dispositivo também pode limitar quais destinos os túneis podem alcançar com `tunnel_allowed` no seu `rport.conf`; um túnel fora dessa lista é recusado com "Tunnel destination is not allowed by client configuration."

Um dispositivo cujo `rport.conf` tem `accept_from_server = false` não aceita túneis do servidor (veja [o que um dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Use `procy forward` para alcançá-lo.
{{< /hint >}}

## Conectar {#connect}

Os túneis ativos aparecem na página **Túneis** e na aba **Túneis** do dispositivo, com a porta do servidor, quem pode se conectar e quando o túnel fecha. Selecione um túnel na página Túneis para ver **Conectar a *dispositivo*** com um comando pronto e um botão **Copiar**. O botão **Conectar** (ou **Abrir**) inicia um cliente para você:

* **SSH**: pede o nome de usuário no dispositivo e abre o cliente SSH do seu sistema por meio de um link `ssh://`, ou a extensão Secure Shell para Chrome, se você a tiver ativado. O comando mostrado é parecido com `ssh -p 20417 <user>@usc1-1.connect.procy.sh`.
* **RDP**: baixa um arquivo `.rdp` para qualquer cliente RDP, ou abre um link `rdp://`, conforme a sua preferência.
* **VNC**: abre um link `vnc://` no seu visualizador VNC.
* **HTTP / HTTPS**: abre a página em uma nova aba do navegador.

Defina os seus padrões em **Configurações → Perfil**: **Nome de usuário RDP padrão**, **Largura** e **altura preferidas da janela**, **Abrir conexões RDP fora do navegador com** e **Usar a extensão Secure Shell para Chrome**. Eles ficam guardados no seu navegador.

O host do túnel é o servidor que mantém a conexão do dispositivo. No Procy hospedado, é um nó regional como `usc1-1.connect.procy.sh`, com as portas 20000–30000; o seu firewall precisa permitir essas portas na saída (veja os [requisitos de rede](/docs/hosted/network-requirements/)). Use sempre o host e a porta que o túnel mostra.

## Fechar um túnel {#close-a-tunnel}

Clique na ação de fechar ao lado do túnel na página Túneis, ou em **Excluir** no menu do túnel na aba Túneis do dispositivo. As conexões abertas pelo túnel são cortadas.

Os túneis também fecham quando um administrador restringe as portas públicas: de **Abertas a todos** para **Com uma lista de IPs**, todo túnel sem lista ou com uma entrada maior que a permitida fecha; para **Desativado**, todos os túneis fecham. As conexões abertas terminam junto com eles. A [atividade dos túneis](/docs/remote-access/tunnel-activity/#why-a-connection-ended) mostra uma conexão assim como "Encerrada: as portas públicas foram restringidas".

## Quando o dispositivo se reconecta {#when-the-device-reconnects}

Um túnel aberto no site, pela API ou com `procy tunnel` volta quando o dispositivo dele se reconecta: depois de uma queda de rede, depois que o dispositivo ou o servidor reiniciou e, em um cluster, também quando o dispositivo volta por outro nó. Ele mantém o seu id, a sua porta quando ela está livre (senão recebe outra, se a porta tinha sido escolhida pelo servidor), a sua lista de IPs, as configurações de proxy e de autenticação básica, e o horário em que foi aberto.

Cada túnel é verificado de novo como se estivesse sendo aberto agora: as portas públicas da sua organização, as solicitações de acesso aprovadas, o `tunnel_allowed` e o `accept_from_server` do dispositivo e as portas permitidas do servidor. Um túnel não volta quando:

* alguém o fechou;
* as portas públicas da organização não o permitem mais;
* o tempo de **Fechar após** dele passou. Ele mantém esse tempo: um túnel aberto por duas horas fecha duas horas depois de aberto, mesmo que o dispositivo tenha ficado fora nesse intervalo;
* ele ficou ocioso pelo tempo de **inatividade** dele. O tempo conta a partir do último uso do túnel, que o servidor anota quando o dispositivo sai e a cada poucos minutos enquanto o túnel está em uso; a reconexão não o zera. Para um túnel anotado por um servidor 0.41 ou anterior, que não anotava o uso, o tempo conta a partir da abertura do túnel;
* ele não pode voltar como era: uma porta escolhida por você que agora está ocupada (ou nenhuma porta livre), um proxy ou uma autenticação básica que o servidor não consegue configurar;
* ele foi aberto em outra organização, por exemplo antes de o dispositivo ser movido. Mover um dispositivo não leva os túneis abertos junto;
* a verificação do `tunnel_allowed` do dispositivo falha ou não responde: o dispositivo verifica os seus túneis um depois do outro, e os que não forem respondidos em cerca de 10 segundos após a reconexão não voltam;
* a versão do dispositivo não pode ser lida, como no caso de uma compilação própria;
* em um cluster, dois nós têm cópias diferentes do túnel (outra lista de IPs, autenticação ou destino) e não é possível saber qual é a mais recente.

Um túnel que volta enquanto as solicitações de acesso do dispositivo ainda não podem ser verificadas é tentado de novo por dois minutos, e não depois do tempo de **Fechar após**; ele não aparece na lista até estar aberto. Depois disso, é abandonado.

Um túnel que volta mantém o limite de transferência da sua organização como está: quando a organização está acima da transferência do plano, o túnel volta com a velocidade reduzida, como os túneis que ficaram abertos.

Em um cluster, fechar um túnel ou restringir a lista de IPs dele fica registrado no banco de dados antes de a alteração ser respondida, para que valha mesmo que o nó pare logo em seguida; se o banco de dados não puder ser alcançado nesse momento, a alteração ainda é feita e respondida, e gravada assim que o banco de dados voltar.

O log do servidor informa qual túnel não voltou e por quê. O próprio dispositivo se conecta de qualquer forma.

Quando o dispositivo volta por uma nova conexão antes que o servidor perceba que a antiga se foi (uma breve queda de rede), o servidor fecha primeiro a conexão antiga e espera até cerca de 3 segundos para que os túneis dela parem, para que voltem nas mesmas portas.

Um túnel com subdomínio recebe uma rota própria no servidor web para esse subdomínio. Quando o túnel termina e a rota não pode ser removida na hora, o servidor tenta de novo em segundo plano e mantém a porta do túnel fora de uso até a rota sumir, para que o subdomínio nunca leve a outro dispositivo.

O host de um túnel que voltou é o nó que mantém o dispositivo agora: em um cluster com um nome por nó, o host pode mudar enquanto a porta permanece. Use sempre o host e a porta que o túnel mostra.

## Alcançar outros hosts por meio de um dispositivo {#reach-other-hosts-through-a-device}

Um dispositivo pode encaminhar para outros hosts na sua rede, por exemplo a página web de uma impressora, um switch ou um servidor sem o cliente Procy. Escolha **Encaminhamento** como serviço, escolha o **Serviço encaminhado** (SSH, RDP, HTTP, ...), informe o **IP / nome do host de destino** como o dispositivo o vê (como `192.168.1.20`) e defina a **Porta do dispositivo**.

O dispositivo precisa ter permissão para alcançar esse destino. Por padrão, ele pode alcançar qualquer endereço; o administrador dele pode restringir isso com `tunnel_allowed` no `rport.conf`, por exemplo `tunnel_allowed = ['127.0.0.0/8']` para permitir túneis somente até o próprio dispositivo. Uma entrada só com uma porta, como `':22'`, permite essa porta no próprio dispositivo; para permiti-la em todos os hosts que o dispositivo alcança, escreva `'0.0.0.0/0:22'`. Os clientes até a versão 0.30.1 entendiam `':22'` como a porta 22 em todos os hosts. Veja o `rport.example.conf` para mais exemplos.

## Gerenciar túneis pela API {#manage-tunnels-through-the-api}

Tudo o que foi descrito acima está disponível pela API. Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/) e o Procy hospedado; para o seu próprio servidor, substitua `procy.sh` pelo endereço dele.

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Listar túneis {#list-tunnels}

Todos os túneis ativos que você pode ver:

```shell
curl -s -u "$CREDS" "$PROCY/tunnels" | jq
```

Os túneis de um dispositivo fazem parte dos detalhes do dispositivo:

```shell
CLIENT_ID=2ba9174e-640e-4694-ad35-34a2d6f3986b
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID" | jq '.data.tunnels'
```

### Criar um túnel {#create-a-tunnel}

`PUT /clients/{client_id}/tunnels` com as configurações como parâmetros de consulta:

```shell
curl -s -u "$CREDS" -X PUT -G "$PROCY/clients/$CLIENT_ID/tunnels" \
  -d remote=22 \
  -d scheme=ssh \
  -d acl=203.0.113.7 \
  -d idle-timeout-minutes=15 | jq
```

*`-G` faz o curl acrescentar os pares `-d` à URL.*

A resposta contém o novo túnel:

```json
{
  "data": {
    "id": "1",
    "lhost": "0.0.0.0",
    "lport": "20417",
    "rhost": "0.0.0.0",
    "rport": "22",
    "lport_random": true,
    "scheme": "ssh",
    "acl": "203.0.113.7",
    "idle_timeout_minutes": 15,
    "tunnel_host": "usc1-1.connect.procy.sh"
  }
}
```

Conecte-se a `tunnel_host` (ou ao endereço do seu servidor, quando ele estiver vazio) na porta `lport`.

Parâmetros:

`remote` (obrigatório)
: A porta do dispositivo, como `22`, ou `<host>:<port>` para encaminhar por meio do dispositivo até outro host, como `192.168.1.20:80`.

`local`
: A porta do servidor. Omita-a para receber uma porta livre aleatória. Ela precisa estar dentro de `used_ports` do servidor (padrão `20000-30000`) e fora de `excluded_ports`.

`scheme`
: O que o túnel transporta: `ssh`, `rdp`, `vnc`, `http`, `https` ou outro esquema de URI com até 15 caracteres. Usado para montar links e para escolher o proxy do navegador.

`protocol`
: `tcp` (padrão), `udp` ou `tcp+udp`.

`acl`
: Endereços IPv4 ou faixas CIDR, separados por vírgulas, que podem se conectar, como `203.0.113.7,198.51.100.0/24`. Omita para permitir qualquer pessoa.

`idle-timeout-minutes`
: Fecha o túnel após esse número de minutos ocioso. Padrão 5, no máximo uma semana (10080).

`skip-idle-timeout`
: `1` mantém o túnel aberto enquanto estiver ocioso. Não o combine com `idle-timeout-minutes`.

`auto-close`
: Fecha o túnel após um tempo fixo, como uma duração do tipo `90m` ou `2h30m` (no máximo 31 dias).

`check_port`
: `0` pula a verificação de que a porta do dispositivo está escutando (somente TCP; ativada por padrão).

`name`
: Um rótulo para o túnel.

`http_proxy`, `host_header`, `auth_user`, `auth_password`
: O proxy integrado para o navegador em servidores auto-hospedados; veja [o proxy reverso abaixo](#reverse-proxy-for-web-pages).

Os erros voltam com um código que você pode testar, por exemplo `ERR_CODE_TUNNEL_TO_PORT_EXIST` (já existe um túnel para essa porta com a mesma lista de acesso), `ERR_CODE_REMOTE_PORT_NOT_OPEN` (nada está escutando na porta do dispositivo), `ERR_CODE_LOCAL_PORT_IN_USE` e `ERR_CODE_INVALID_ACL`. No Procy hospedado, uma organização no seu [limite rígido de transferência](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) recebe `403` com `ERR_CODE_TRANSFER_LIMIT` para novos túneis.

Quando as [portas públicas](#public-ports-in-your-organization) da sua organização não permitem o túnel, a resposta vem antes de o dispositivo receber qualquer pergunta:

| Código | HTTP | Mensagem |
| --- | --- | --- |
| `ERR_CODE_PUBLIC_PORTS_OFF` | 403 | Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT. |
| `ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED` | 400 | This organization allows public ports only with an IP list. Add the addresses that may connect. |
| `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE` | 400 | *entry* is wider than this organization allows (at most /8 for IPv4, /32 for IPv6). |
| `ERR_CODE_PUBLIC_PORTS_UNKNOWN` | 503 | The server couldn't check this organization's public ports setting. Try again in a minute. |

`ERR_CODE_PUBLIC_PORTS_UNKNOWN` significa que o servidor não conseguiu ler a configuração. Nesse caso, ele não abre nenhuma porta nova e não fecha nenhuma que esteja aberta. Um dispositivo que recusa conexões feitas pelo servidor responde `409` com `ERR_CODE_DEVICE_REFUSES_SERVER`: "NAME doesn't accept connections made by the Procy server (its [connections] accept_from_server setting)."

### Alterar quem pode se conectar {#change-who-may-connect}

Substitua a lista de acesso de um túnel em execução:

```shell
curl -s -u "$CREDS" -X PUT "$PROCY/clients/$CLIENT_ID/tunnels/1/acl" \
  -H 'Content-Type: application/json' \
  --data-raw '{"acl": "203.0.113.7,198.51.100.0/24"}'
```

As conexões abertas a partir de um endereço que a nova lista não permite terminam na hora; as de endereços permitidos continuam. A atividade dos túneis mostra cada uma delas como "Encerrada: não está mais na lista de IPs do túnel". Pelo proxy do navegador, as páginas e websockets abertos a partir de um endereço assim também terminam. Uma lista inválida não muda nada, assim como uma que as portas públicas da sua organização não permitem: a resposta é o código da tabela acima.

### Fechar um túnel pela API {#close-a-tunnel-through-the-api}

```shell
curl -s -u "$CREDS" -X DELETE "$PROCY/clients/$CLIENT_ID/tunnels/1"
```

Adicione `?force=1` para fechá-lo mesmo com conexões abertas.

### Túneis salvos {#stored-tunnels}

Os túneis salvos são configurações de túnel guardadas por dispositivo: `GET`, `POST`, `PUT` e `DELETE` em `/clients/{client_id}/stored-tunnels`. Veja a [referência da API](/docs/api/).

Salvar um túnel que as portas públicas da sua organização não deixariam iniciar é recusado com o mesmo código que iniciá-lo. Os túneis salvos antes de uma alteração continuam lá; a interface web marca os que não podem iniciar, por exemplo "Não pode iniciar enquanto as portas públicas estiverem desativadas".

## Túneis que o próprio dispositivo abre {#tunnels-the-device-opens-itself}

Um dispositivo também pode abrir túneis ao iniciar, listados como `remotes` no seu `rport.conf`:

```toml
[client]
  remotes = ['22', '3389:3389']
```

`'22'` disponibiliza a porta 22 do dispositivo em uma porta aleatória do servidor; `'2222:22'` usa a porta 2222 do servidor. Esses túneis ficam ativos enquanto o dispositivo estiver conectado e mantêm uma porta aberta o tempo todo, então prefira os [túneis sob demanda](/docs/remote-access/on-demand-tunnels/), a menos que você precise de uma porta fixa.

Os túneis próprios do dispositivo seguem as portas públicas da sua organização como qualquer outro. Um túnel que a configuração não permite não é aberto; o dispositivo se conecta mesmo assim, e todo o resto funciona: comandos, scripts, terminais e `procy forward`. Isso vale também para clientes mais antigos. Um dispositivo com `accept_from_server = false` não abre túneis próprios: ele registra `remotes are ignored: [connections] accept_from_server = false` e se conecta sem eles.

## Proxy reverso para páginas web {#reverse-proxy-for-web-pages}

**Somente auto-hospedado.** Um servidor auto-hospedado pode colocar o seu próprio proxy reverso HTTPS na frente de um túnel, para que você abra a interface web de um dispositivo (roteador, switch, NAS) com o certificado válido do servidor em vez do certificado autoassinado do dispositivo e, opcionalmente, protegida por nome de usuário e senha. O mesmo proxy serve o [noVNC](/docs/remote-access/novnc-proxy/) e o [RDP no navegador](/docs/remote-access/rdp-proxy/). Ele não está disponível no Procy hospedado; a interface web oculta a opção quando o servidor não a oferece.

{{< mermaid class="text-center">}}
flowchart LR
  0[Seu navegador] --> 1[Proxy HTTPS no servidor] --> 2[Túnel] --> 3[Cliente Procy] --> 4[Servidor web]
{{< /mermaid >}}

Ative-o com um certificado e uma chave na seção `[server]` do `rportd.conf` e reinicie o `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
```

O certificado precisa corresponder ao nome de host com o qual você abre os túneis, então acesse o servidor pelo nome, não pelo endereço IP. Se você executa a API com o mesmo nome, pode usar o mesmo certificado. Você também pode deixar o próprio servidor obter um certificado com `tunnel_enable_acme` (veja [o ACME integrado](/docs/self-hosting/securing-rportd-with-https/#use-the-built-in-acme)).

Com o proxy ativado, o formulário de túnel mostra **Abrir no navegador pelo proxy HTTP integrado** para HTTP e HTTPS. Pela API, adicione `http_proxy=1`:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=192.168.1.1:443 \
  -d scheme=https \
  -d acl=203.0.113.7 \
  -d http_proxy=1 \
  -d host_header=router.lan \
  -d auth_user=admin \
  -d auth_password='<password>' | jq
```

* O proxy escuta na porta do servidor do túnel; o túnel bruto por trás dele fica vinculado somente a localhost. A lista de acesso se aplica ao proxy.
* `host_header` substitui o cabeçalho `Host` enviado ao dispositivo, para servidores web que exigem um nome específico. Por padrão, o cabeçalho do seu navegador é repassado.
* `auth_user` e `auth_password` (os dois ou nenhum) colocam uma autenticação HTTP básica na frente da página.

Abra `https://procy.example.com:<lport>/`, ou o `tunnel_url` da resposta se o servidor usar [subdomínios](/docs/remote-access/tunnels-on-subdomains/).
