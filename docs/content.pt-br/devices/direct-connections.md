---
title: "Conexões diretas"
weight: 28
slug: direct-connections
source_hash: e7194d025a1698c20ca2c356967d3de3e4633b0b9b42448948d4ebbe0f36e04d
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** As conexões diretas precisam da versão 0.52.0 ou posterior do cliente do Procy no dispositivo. O `procy` no seu
computador precisa da versão 1.17.0. A versão 0.53.0 do cliente e a 1.18.0 do `procy` são mais rápidas, e com esse cliente os dados
de páginas web podem passar pelo Procy quando não há caminho direto.
{{< /hint >}}

Em uma conexão direta, os dados vão direto entre as duas pontas, criptografados de uma à outra. Isso também é chamado de ponto
a ponto. O Procy só apresenta as duas pontas uma à outra: repassa uma solicitação curta e a resposta. **Os dados em si não
passam pelo Procy.** Quando as duas pontas estão na mesma rede, os dados não saem dela, e a velocidade da linha de internet não
importa. Veja [quando o caminho direto é mais rápido](#how-fast-it-is).

Esta página é para os administradores de uma organização no Procy e para quem administra a rede de um local. Estes encontram o
que precisam em [o que a rede precisa permitir](#what-the-network-must-allow).

## O que pode ir diretamente {#what-can-go-directly}

| Conexão | Onde você escolhe | Se não houver caminho direto |
| --- | --- | --- |
| [Entre dois dispositivos](/docs/remote-access/tunnels-between-devices/) | no túnel, ou no [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) de onde ele vem | você escolhe: pelo Procy, ou nada |
| [De um computador com o `procy`](/docs/remote-access/connecting-with-procy/#straight-to-the-device) | para a organização, ou no comando | você escolhe, como acima |
| [De páginas web](#tunnels-from-web-pages) do seu próprio aplicativo até um programa em um dispositivo | no túnel; o aplicativo pode permitir menos | a sua escolha, como acima |

Há três opções:

| Opção | Na API | O que faz |
| --- | --- | --- |
| **Pelo servidor do Procy** | `relay` | Como sempre. Funciona em qualquer rede que deixe os dispositivos alcançarem o Procy. É o padrão. |
| **Diretamente quando possível** | `direct_first` | Direto onde as redes permitem; caso contrário, pelo servidor do Procy. |
| **Somente diretamente** | `direct` | Nunca pelo servidor do Procy. Onde as redes não permitem uma conexão direta, não há nenhuma. |

Com **Diretamente quando possível**, a primeira conexão pode esperar até 4 segundos enquanto tenta. Se o dispositivo
não foi alcançado diretamente nos últimos tempos, ela espera só um segundo, e a tentativa continua em segundo plano. Veja
[quais dispositivos podem se conectar diretamente](#which-devices-can-connect-directly).

De qualquer forma, os dados são criptografados de uma ponta à outra: o servidor do Procy repassa o que não consegue ler.

Com o `procy`, estes podem ir diretamente: `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` e `connect`.

Estes continuam no servidor do Procy: as portas públicas, já que são portas desse servidor; as páginas de terminal, de área de
trabalho remota e de arquivos do site; e o `procy mount`, porque o servidor entra no dispositivo por ele.

**Você configura tudo isso no Procy, e nada nos dispositivos.** As mudanças chegam a um dispositivo conectado em segundos, sem
reiniciar.

## O que a rede precisa permitir {#what-the-network-must-allow}

Muitas vezes não há nada a mudar. As duas pontas perguntam a um servidor na internet qual é o endereço externo delas (isso se
chama STUN) e depois enviam pacotes uma à outra de dentro para fora. A maioria dos roteadores deixa as respostas entrarem.

**Saída**, da rede de cada ponta:

| De | Destino | Porta | Por quê |
| --- | --- | --- | --- |
| Dispositivo | `connect.procy.sh` | TCP 80 ou 443 | A conexão do dispositivo com o Procy, veja os [requisitos de rede](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Computadores e navegadores | `procy.sh` | TCP 443 | A apresentação |
| Todos eles | `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Descobrir o endereço externo (STUN) |
| Todos eles | qualquer um | UDP, qualquer porta | A própria conexão direta |

Estes são os nomes do Procy hospedado. Para o seu próprio servidor, use os nomes das [configurações](#on-your-own-server) dele.
Os endereços fixos estão nos [requisitos de rede](/docs/hosted/network-requirements/#if-your-firewall-allows-ip-addresses-only).

**Entrada**, nada, a menos que os roteadores sejam restritivos demais. Alguns roteadores e firewalls usam outra porta externa
para cada destino (NAT simétrico), o que é comum em redes de empresas. Quando as duas pontas têm um roteador assim, ou uma o tem
e a outra só deixa entrar remetentes conhecidos, elas não conseguem se encontrar. Nesse caso, [encaminhe uma porta UDP](#forward-a-port)
para o dispositivo.

### Encaminhar uma porta {#forward-a-port}

Uma porta UDP basta para todas as conexões diretas de um dispositivo, de todos os tipos. A regra no roteador ou no firewall:

| Regra | Valor |
| --- | --- |
| Protocolo | UDP |
| Porta externa | uma porta à sua escolha, por exemplo 7651 |
| Encaminhar para | o endereço interno do dispositivo e uma porta UDP livre nele, por exemplo 7651 |
| Origens permitidas | qualquer endereço, se as pessoas ou os navegadores podem estar em qualquer lugar; senão, os endereços das outras pontas |

Depois, informe o Procy: abra a página do dispositivo, aba **Túneis**, cartão **Conexões diretas**, e escolha **Configurar** ao
lado de **Porta UDP encaminhada**.

- **Porta UDP do dispositivo**: aquela para a qual a regra leva.
- **Porta externa**: somente se for outra.
- **Endereços públicos do local**: normalmente vazio, já que o Procy descobre o endereço sozinho. Se o local tiver vários links
  de internet ou endereços externos, informe aqueles dos quais a porta é encaminhada.

Salvar encerra as conexões diretas abertas do dispositivo; as novas usam a porta.

Preste atenção a estes três pontos do lado da rede:

- **Dê ao dispositivo um endereço fixo** na rede dele; senão, um dia a regra levará a outro lugar.
- **O firewall do próprio dispositivo** também precisa deixar a porta entrar:

  ```sh
  sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
  sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
  ```

  No Windows, no PowerShell como administrador:

  ```powershell
  New-NetFirewallRule -DisplayName 'Procy direct connections' -Direction Inbound -Action Allow `
    -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
  ```

- **O que o dispositivo envia por essa porta** precisa sair com o mesmo endereço e a mesma porta externos que são encaminhados.
  A maioria dos roteadores faz isso sozinha. Em um local com vários endereços externos, talvez seja preciso adicionar uma regra
  de NAT de saída (de origem) para essa porta.

Em IPv6 nada é encaminhado. Se o seu firewall bloqueia IPv6 de entrada, você pode abrir a mesma porta UDP para o dispositivo.

### Vários dispositivos atrás de um roteador {#several-devices-behind-one-router}

Cada dispositivo precisa de uma porta externa própria. A porta no dispositivo pode ser a mesma:

| Externo | Encaminhado para | No Procy, para esse dispositivo |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | porta UDP 7651 |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | porta UDP 7651, porta externa 7652 |

### O que a porta aberta expõe {#what-the-open-port-exposes}

- **Ela só responde a conexões anunciadas.** Cada uma precisa primeiro ser anunciada pelo Procy, que verifica quem pede.
  Qualquer outra coisa que chegue à porta não recebe nenhuma resposta, então uma varredura de portas não consegue saber que há
  algo ali.
- **Ela só leva ao que está configurado no Procy.** Uma página web alcança um único programa, um túnel entre dispositivos o seu
  único destino, e uma pessoa o que o acesso dela permite. O dispositivo verifica de novo o que as próprias configurações dele
  recusam.
- **Todo o tráfego é criptografado** entre as duas pontas, e cada uma verifica a chave da outra.
- **Ela não dá acesso de manutenção.** Ninguém consegue entrar no dispositivo nem no Procy por essa porta. A conexão que o
  próprio Procy usa para o dispositivo é outra, que o dispositivo abre de dentro.
- **Os logs** não têm endereços externos, nem tokens, nem nenhum dos dados.

## Entre dispositivos {#between-devices}

Crie ou edite um [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices) e, em
**Caminho dos dados**, escolha **Diretamente quando possível** ou **Somente diretamente**. Em um perfil de dispositivos, a opção
fica no formulário do túnel e vale para o túnel de cada dispositivo. Os dois dispositivos precisam do cliente do Procy 0.52.0;
com um mais antigo, **Diretamente quando possível** passa pelo servidor do Procy, e **Somente diretamente** mostra que o
dispositivo precisa de uma atualização.

Todo o resto continua como está: as origens permitidas, as chaves dos dispositivos, o failover, os limites e a atividade. Os dois
dispositivos também mantêm aberta a conexão criptografada deles pelo Procy enquanto a direta é usada. Ela não transporta dados
nesse tempo, mas quando termina, por exemplo porque você desativa o túnel, a conexão direta também termina.

## Pessoas com o procy {#people-with-procy}

Em **Configurações → Organização → Conexões diretas**, **Conexões das pessoas** diz como o `procy` se conecta, a menos que um
comando diga outra coisa. Veja [direto para o dispositivo](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Túneis de páginas web {#tunnels-from-web-pages}

Alguns aplicativos web mostram ou carregam dados que ficam em um computador de um local. Normalmente esses dados fazem um desvio
por um servidor na internet. Com um túnel de páginas web, as páginas do aplicativo no navegador de uma pessoa trocam esses dados
diretamente com um programa no dispositivo. O navegador não precisa de nada instalado; ele pode perguntar uma vez à pessoa se a
página pode acessar dispositivos da rede local.

Você precisa ser **administrador** no Procy, e o aplicativo precisa [ter suporte a isso](#for-developers).

1. **Uma vez para a organização:** abra **Configurações → Organização → Conexões diretas**. Adicione a chave pública com que o
   aplicativo assina e os endereços das páginas dele, por exemplo `https://app.example.com`. O fornecedor do aplicativo informa
   os dois. O cartão também mostra o **Endereço para o aplicativo** e os **Servidores STUN**, de que o fornecedor precisa.
2. **Para cada dispositivo:** abra **Túneis**, escolha **Novo túnel** e faça-o começar de páginas web. Escolha o dispositivo e
   informe um nome e a **porta** em que o programa escuta no dispositivo. Em **Caminho dos dados**, escolha se os dados podem passar
   pelo Procy quando não há caminho direto.

Alguns aplicativos fazem os dois passos sozinhos. Um aplicativo assim leva você uma vez ao Procy, a uma página que diz o que ele pede:
os endereços das páginas dele, as portas nos dispositivos e se os dados podem passar pelo Procy. Depois de **Aprovar**, ele configura
os túneis dele até os seus dispositivos, somente até essas portas, e você não digita nenhuma chave. Se já houver uma aprovação do
mesmo aplicativo, a página mostra o que mudaria; aprove somente se você esperava por isso. Em **Configurações → Organização →
Conexões diretas** você pode desativar um aplicativo, ou removê-lo com os túneis dele. O que ele muda fica no log de auditoria com o
nome dele.

O programa precisa escutar no próprio dispositivo (`127.0.0.1`), para que a porta não fique aberta na rede do dispositivo.
Ele precisa escutar o tempo todo, mesmo sem nenhuma página conectada: caso contrário, a verificação diz que o programa não
responde (`unavailable` com o motivo `program`). Um dispositivo pode ter um túnel de páginas web, e até 64 navegadores podem
estar conectados a ele ao mesmo tempo. Uma página pode estar conectada a vários dispositivos, cada um com o seu próprio
túnel.

{{< hint type=important >}}
**Confira a porta.** As páginas alcançam qualquer programa que escute nela. O programa precisa verificar
[a primeira linha](#the-first-line) de cada conexão, para que nada mais no dispositivo possa fingir que vem do Procy. Não informe a
porta de um banco de dados, de um compartilhamento de arquivos ou de outro programa que não foi feito para isso.
{{< /hint >}}

**Quem entra.** Para cada conexão, o aplicativo assina um token para um navegador e um dispositivo, que expira em até 5 minutos.
O servidor do Procy e o dispositivo o verificam com a chave pública, e o servidor só deixa pedir as páginas que você informou. Sem
uma chave, ninguém entra. O que uma pessoa pode ver ou fazer depende do aplicativo.

Para o **Caminho dos dados** vale a mais restrita de duas escolhas: a sua no túnel e a do aplicativo no token. Se o aplicativo não
permitir o caminho pelo Procy, os dados dele vão somente diretamente. Os dados que passam pelo Procy contam como tráfego da sua
organização, e o dispositivo precisa do cliente do Procy 0.53.0 para isso.

Um token abre este único programa e nada mais: nenhuma outra porta ou dispositivo, e nenhum acesso de manutenção. Se o
`rport.conf` do dispositivo tiver uma lista `tunnel_allowed` que deixa a porta de fora, ou recusar conexões do servidor, não há
túnel. As mudanças do túnel ficam no log de auditoria como `client.direct`, com os valores antigos e novos e quem as fez; as das
chaves e das páginas, como `organization.direct`.

### O arquivo do programa {#the-programs-file}

O cliente do Procy grava um arquivo, `program.json`, que informa ao programa o que ele precisa. Ele fica na primeira destas pastas
que existir ou puder ser criada; a página do túnel mostra qual:

| | Linux | Windows |
| --- | --- | --- |
| Primeiro | `/var/lib/procy-direct` | `C:\Program Files\procy-direct` |
| Senão | a pasta `direct` no diretório de dados do cliente, normalmente `/var/lib/rport/direct` | a pasta `direct` no diretório de dados do cliente |

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

| Campo | O que é |
| --- | --- |
| `device` | O ID do dispositivo, que os tokens indicam |
| `target` | O endereço do túnel. Um programa que encontra ali um endereço diferente do seu não recebe conexões |
| `fingerprint` | A impressão digital da chave do dispositivo, que as páginas do aplicativo verificam |
| `secret` | Prova ao programa que uma conexão vem do cliente do Procy. Continua o mesmo até o arquivo ser removido |
| `api` | Onde os programas do dispositivo podem listar e fechar conexões |

Outros campos podem vir depois. O arquivo é gravado sempre que o túnel muda, então leia-o de novo quando o segredo não
corresponder.

**Quem pode lê-lo.** O próprio usuário do cliente e os administradores. Um programa que roda como outro usuário ganha acesso por
meio de um grupo, de uma de duas formas:

- **A pasta tem o grupo.** Quem instala o programa cria a pasta antes, e nada precisa ser informado no Procy. No Linux, para um
  programa do grupo `example-app`:

  ```sh
  sudo install -d -o rport -g example-app -m 2750 /var/lib/procy-direct
  ```

  No Windows, no PowerShell como administrador:

  ```powershell
  New-Item -ItemType Directory 'C:\Program Files\procy-direct'
  icacls 'C:\Program Files\procy-direct' /grant 'example-app:(OI)(CI)RX'
  ```

- **O grupo está no túnel**, em **Grupo do programa**. No Linux, o usuário do cliente precisa estar nesse grupo, e o programa
  precisa de um jeito de entrar na pasta.

Grupos em que todos estão, como `users`, `nogroup`, `Everyone` ou `Domain Users`, são recusados no túnel e ignorados na pasta. O
cliente só usa a pasta se ela pertencer ao usuário do cliente ou ao root e se os outros não puderem gravar nela.

### A primeira linha {#the-first-line}

O programa recebe uma conexão TCP para cada fluxo que uma página abre. O cliente do Procy **sempre envia uma linha primeiro**,
antes de qualquer coisa da página:

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

Ela é JSON e termina com uma quebra de linha. O programa compara `secret` com o de `program.json` e fecha a conexão quando ele
está errado ou falta. `fingerprint` é a impressão digital da chave do navegador, aquela para a qual o token do aplicativo foi
assinado. Depois da quebra de linha vêm os bytes da página.

**Esta linha faz parte da interface e continua.** Versões futuras podem adicionar campos a ela, que os programas precisam
ignorar, mas não vão deixá-la de fora nem mudar o significado destes campos enquanto `v` for 1.

## Quais dispositivos podem se conectar diretamente {#which-devices-can-connect-directly}

Para cada dispositivo que usa conexões diretas, o Procy guarda se elas funcionam bem, e mostra isso com um ícone ao lado do status do
dispositivo na lista de dispositivos, na lista de túneis e no mapa:

| Estado | O que significa |
| --- | --- |
| **Funciona diretamente** | A maioria dos outros consegue se conectar a ele diretamente |
| **Diretamente com algumas redes** | Depende da rede na outra ponta |
| **Passa pelo Procy** | Não foi possível alcançá-lo diretamente nos últimos tempos, ou a rede ou o cliente dele não permite |
| **Não verificado recentemente** | Não se sabe: o dispositivo está offline, ou a última verificação dele é antiga demais |

Passe o mouse sobre o ícone para ver o motivo, e quando o dispositivo foi verificado e alcançado diretamente pela última vez. A página
do dispositivo também diz isso. Na lista de dispositivos você pode filtrar pelo estado.

O estado vem das verificações feitas quando um dispositivo se conecta, é atualizado ou recebe outra configuração, e depois pelo menos a
cada hora; e de conexões reais, testes e testes de velocidade. Uma verificação vale por 3 horas e uma conexão que falhou, por uma hora,
porque as redes mudam. O estado é só uma indicação que poupa espera: **Diretamente quando possível** ainda tenta o caminho direto toda
vez, e **Somente diretamente** sempre tenta por completo.

## Verificar e testar {#check-and-test}

Você encontra as duas coisas na página do dispositivo, aba **Túneis**, cartão **Conexões diretas**, e na página de um túnel de
páginas web.

**Verificar agora** pergunta ao dispositivo o que ele consegue ver: se os servidores STUN respondem a ele, atrás de que tipo de
roteador ele está, se a porta encaminhada é alcançada de fora e se o programa aceita conexões. O Procy também faz isso sozinho
a cada 10 minutos, mais ou menos, para os dispositivos com um túnel de páginas web. Uma verificação nunca atrapalha as conexões
abertas.

| Resultado | O que significa |
| --- | --- |
| **Pronto** | A maioria dos navegadores, computadores e dispositivos consegue passar |
| **Depende da rede** | Depende da rede da outra ponta. Uma porta encaminhada resolve |
| **O UDP está bloqueado em …** | O dispositivo não recebeu nenhuma resposta da internet por UDP. Outros na mesma rede ainda podem alcançá-lo |
| **A porta encaminhada não é alcançada** | A regra no roteador, ou um firewall |
| **O programa não responde** | Nada aceita conexões na porta do túnel |
| **Desconhecido**, **Ainda não verificado** | A própria verificação falhou, ou ainda não houve nenhuma. Tente de novo |

A página também indica um dispositivo que está offline, precisa de uma atualização ou não permite conexões diretas.

**Testar deste navegador** faz uma conexão direta de verdade do navegador em que você está até o dispositivo e a fecha de novo.
Ele não envia nada ao programa. Este é o teste a usar: se funcionar de fora do local, a rede está certa. Se falhar, ele diz em
qual ponta o UDP está bloqueado, até onde isso pode ser determinado.

O **Teste de velocidade**, ao lado, mede a velocidade dos dados entre o seu navegador e o dispositivo: primeiro diretamente, depois pelo
Procy, nos dois sentidos, alguns segundos cada. Assim você vê qual caminho é mais rápido de onde você está. No máximo 50 MB em cada
sentido passam pelo Procy e contam como tráfego. A sua própria rede também influencia: em casa o resultado é diferente do escritório.

Com o `procy`, `procy --path direct forward DEVICE PORT` tenta o mesmo a partir do seu computador, e `procy direct check DEVICE`
mostra a verificação.

### Se não funcionar {#if-it-doesnt-work}

| O que você vê | Motivo provável |
| --- | --- |
| Funciona na rede do local, mas não de fora | Um roteador restritivo ou UDP bloqueado. [Encaminhe uma porta](#forward-a-port) |
| A porta encaminhada não é alcançada | O firewall do próprio dispositivo, uma porta ou um endereço externo errado, ou falta a regra de saída |
| Só funciona de alguns lugares | A outra rede bloqueia UDP, por exemplo em um hotel ou em uma rede de empresa restritiva |
| Um túnel entre dispositivos mostra "Por enquanto, pelo servidor do Procy" | Não há caminho direto no momento. Ele é tentado de novo depois de 2 minutos |

Um scanner de portas não consegue verificar a porta encaminhada, porque ela não responde. Para ver se os pacotes chegam, execute
isto em um dispositivo Linux e envie algo de **fora** da rede:

```sh
sudo tcpdump -n -i any udp port 7651          # on the device
echo test | nc -u -w1 203.0.113.10 7651       # outside
```

O pacote precisa aparecer no dispositivo. Não há resposta, e isso está certo.

## O que você vê no Procy {#what-you-see-in-procy}

- A página **Túneis** lista os túneis de páginas web junto com os outros. O **Mapa** dela desenha as conexões diretas como uma
  linha reta entre as duas pontas.
- A [atividade dos túneis](/docs/remote-access/tunnel-activity/) mostra **Direto** para cada conexão de um túnel entre
  dispositivos e do `procy` que foi diretamente. As duas pontas informam os bytes dela, e eles não contam como tráfego da sua
  organização. As conexões de páginas web não aparecem ali; a página do túnel mostra quantos navegadores estão conectados
  diretamente.

## Qual é a velocidade {#how-fast-it-is}

A conexão direta segue o caminho mais curto, e é isso que decide quando ela é mais rápida:

- **As duas pontas na mesma rede: diretamente, com folga.** Os dados pelo Procy saem da rede pela linha de internet e voltam. Em um local
  com 30 Mbit/s de upload, são no máximo cerca de 4 MB/s, não importa o que a rede interna consegue. Diretamente, o mesmo arquivo vai
  na velocidade da rede interna: mais de 100 MB/s a partir de um navegador em uma rede de 1 ou 2,5 Gbit/s, em um computador rápido o
  bastante.
- **Você está em outro lugar: mais ou menos igual** quando o upload do local é a parte mais lenta, porque os dois caminhos precisam dele.
- **Linhas longas ou imperfeitas: geralmente diretamente.** A velocidade cai menos quando pacotes se perdem, veja a tabela.
- **As duas pontas com linhas rápidas, muito distantes e sem pacotes perdidos:** o caminho pelo Procy pode ser um pouco mais rápido,
  porque o servidor dele está no caminho e responde antes.

Os dados diretos também não saem mais uma vez da nuvem. Por isso não são tráfego da sua organização, e arquivos grandes não custam nada
em transferência de dados para fora da nuvem (egress).

Medido em laboratório, uma conexão com a versão 0.53 e um servidor no meio do caminho entre as pontas, em MB/s **diretamente / pelo
Procy**:

| Linha | Ida e volta | Nenhum pacote perdido | 1 em 10.000 perdido | 1 em 1.000 perdido |
| --- | --- | --- | --- | --- |
| 100 Mbit/s | < 1 ms | 11 / 12 | 11 / 12 | 11 / 12 |
| 100 Mbit/s | 30 ms | 11 / 12 | 11 / 11 | **11** / 3 |
| 100 Mbit/s | 80 ms | 11 / 11 | **11** / 9 | **10** / 1 |
| 1 Gbit/s | 30 ms | 23 / 25 | **36** / 14 | **23** / 4 |
| 1 Gbit/s | 80 ms | **22** / 14 | **25** / 6 | **16** / 1 |

- **As suas linhas são outras.** Use o [teste de velocidade](#check-and-test) na página do dispositivo, ou copie um arquivo grande com
  `procy --path direct` e com `procy --path relay`.
- **Em redes muito rápidas, o limite são os computadores**, porque um programa criptografa cada pacote. Uma conexão do `procy` ou entre
  dois dispositivos chegou a cerca de 60 MB/s; os navegadores usam várias ao mesmo tempo e chegaram a cerca de 150 MB/s.
- **A versão 0.52 era muito mais lenta** diretamente a distância. Atualize o cliente do Procy no dispositivo, e o `procy`.
- **Estabelecer a conexão** leva até cerca de um segundo a mais do que pelo servidor.

## No seu próprio servidor {#on-your-own-server}

O servidor 0.52.0 tem as conexões diretas. Para dispositivos e pessoas fora de uma mesma rede, ele precisa de servidores STUN no
`rportd.conf`:

```toml
[direct]
  stun_listen = "0.0.0.0:3478"
  stun_servers = ["stun1.example.com:3478", "stun2.example.com:3478"]
```

- `stun_listen` torna este servidor um servidor STUN nesse endereço UDP. Abra a porta no firewall dele. O STUN informa a um
  computador o próprio endereço externo dele, e nada mais; ele não transporta dados.
- `stun_servers` são aqueles a que os dispositivos, os navegadores e o `procy` perguntam: normalmente o próprio nome deste
  servidor. Se puder, informe dois com endereços IP diferentes; senão, o Procy não consegue saber o quão restritivo é o roteador
  de um dispositivo. Outros servidores STUN também funcionam.

Em um cluster, `stun_servers` precisa ser igual em todos os nós. Veja também [atualizar para a 0.52](/docs/self-hosting/postgres/#upgrading-to-052).

## Para desenvolvedores {#for-developers}

O aplicativo assina os tokens, e as páginas dele usam um pequeno módulo JavaScript sem dependências. O módulo, o formato dos
tokens, o protocolo e como um aplicativo pede aprovação e configura os túneis dele estão descritos
[junto ao código-fonte](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md).

**O aplicativo decide com o token** se os dados podem passar pelo Procy: com o claim `"path": "direct_first"` eles podem quando não há
caminho direto, e sem ele vão somente diretamente. A página não faz mais nada para isso. `client.way` diz qual é o caminho.

**Teste antes de contar com isso.** `test()` no módulo descobre, a partir do navegador de uma pessoa, se uma conexão direta pode
ser feita, para que o aplicativo possa usar outro caminho quando não puder. Ele precisa de um token assinado, como uma conexão, e
não abre um fluxo até o programa. Ele responde com um JSON como

```json
{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}
```

| `reason` | O que significa |
| --- | --- |
| `no_direct_connection` | As redes não permitem; `detail` diz mais, veja abaixo |
| `offline` | O dispositivo não está conectado ao Procy |
| `not_set_up` | O dispositivo não tem túnel de páginas web, ou ele está desativado |
| `update_needed` | O cliente do Procy do dispositivo é antigo demais |
| `refused_by_device` | O próprio `rport.conf` do dispositivo não permite |
| `unavailable` | As conexões diretas não funcionam no dispositivo; a página dele no Procy diz por quê |
| `refused` | O token não é válido |
| `relay_only` | O túnel está configurado para passar somente pelo servidor do Procy |
| `wrong_device` | A resposta veio de um dispositivo diferente do que o aplicativo esperava |
| `busy`, `rate_limited` | Conexões ou tentativas demais. Tente de novo mais tarde |
| `unsupported` | O navegador não consegue fazer conexões diretas, ou as configurações dele as desativam |
| `signaling` | Não foi possível alcançar o servidor do Procy, ou a página não é uma das da organização: o navegador esconde dessa página a recusa do servidor |

Com `no_direct_connection`, `detail` diz o que provavelmente está no caminho, até onde isso pode ser determinado: o UDP está
bloqueado na ponta do navegador (`browser_udp`), na do dispositivo (`device_udp`) ou nas duas (`both_udp`), ou os roteadores são
restritivos demais (`no_path`).

**A partir do servidor da sua aplicação**, a [API](https://procy.sh/docs/api/) tem a verificação de um dispositivo. Ela aceita um
usuário ou um token de API com a permissão **tunnels**:

```sh
curl -s -u "$CREDS" https://procy.sh/api/v1/clients/DEVICE_ID/direct/check           # the last one, at once
curl -s -u "$CREDS" -X POST https://procy.sh/api/v1/clients/DEVICE_ID/direct/check   # check now
```

A resposta tem `result` (`ready`, `depends`, `unavailable` ou `unknown`), `reason` e `checked_at`. `unavailable` significa que
nenhum navegador conseguiu passar, e `unknown`, que a própria verificação falhou. Os administradores configuram os túneis com
`PUT /clients/{client_id}/direct`, e as chaves e as páginas da organização com `PUT /organization/direct`.
