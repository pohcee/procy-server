---
title: "Conectar-se com o procy: SSH, RDP e encaminhamento de portas"
weight: 9
slug: connecting-with-procy
source_hash: 212a00994d2642fe41a39831ddeb4a0ba19bc4cbdd61aac0f6bdb8eb599cb69d
---
{{< toc >}}

O comando `procy` conecta o seu computador a um serviço em um dispositivo (SSH, área de trabalho remota, uma página web, um banco de dados, qualquer porta TCP) por meio do seu login. Nenhuma porta é aberta no servidor Procy para isso, e o seu computador só precisa de HTTPS de saída (porta 443) até o seu servidor Procy. Funciona com o Procy hospedado e com servidores auto-hospedados, no Linux, no macOS e no Windows.

```shell
procy ssh web-01                    # uma sessão SSH
procy rdp office-pc                 # o seu aplicativo de área de trabalho remota
procy forward erp-gateway 11112     # uma porta do dispositivo em localhost:11112
```

## Instalar {#install}

No Linux, e no macOS pelo Terminal (execute de novo para atualizar):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

No macOS, o instalador não consegue adicionar por você os programas que faltam; se ele citar algum, como o `jq`, instale-o (por exemplo com o Homebrew) e execute o instalador de novo.

No Windows, no PowerShell (execute de novo para atualizar):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Em seguida, faça login (com o nome do seu próprio servidor, se você mesmo o hospeda):

```shell
procy login --host procy.sh
```

As conexões são feitas por um pequeno programa que vem com o procy-cli: o `procy.exe` no Windows e, no Linux e no macOS, o `procy-drive`, que o `procy` baixa da [versão](https://github.com/pohcee/procy-cli/releases) correspondente na primeira vez e verifica. Ele roda no Linux (64 e 32 bits, Intel e ARM), no macOS (Intel e Apple Silicon) e no Windows. Veja o [procy-cli](/docs/api-and-cli/cli/) para todos os comandos.

Você precisa da permissão **tunnels** e de acesso ao dispositivo, como para os túneis na interface web.

O `procy` é para pessoas. Para uma máquina que não consegue executá-lo nem entrar, como um terminal de depósito, use um [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/) (beta).

## Encaminhar uma porta {#forward-a-port}

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` escuta no seu computador, somente em `localhost` (`127.0.0.1` e `::1`), e repassa cada conexão feita a essa porta para o dispositivo. Informe um host para alcançar outra máquina na rede do dispositivo; sem ele, o destino é o próprio dispositivo. O comando exibe:

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* A porta local é a porta do dispositivo, a menos que você informe outra com `--local`. Se ela estiver em uso, o `procy` avisa e para; ele nunca escolhe outra porta por conta própria.
* Ele roda até você pressionar Ctrl+C. Não há limite de inatividade. Ele para quando você sai, perde o acesso ao dispositivo, ou quando o dispositivo ou as configurações dele recusam a conexão. Quando o servidor ou o dispositivo fica indisponível por um momento, ele continua escutando (veja [abaixo](#when-the-server-or-the-device-is-away-for-a-moment)).
* Aponte o seu programa para `localhost:11112`.

## SSH, arquivos e área de trabalho remota {#ssh-files-and-remote-desktop}

Estes comandos usam a mesma conexão e não precisam de nenhuma porta no servidor:

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

O `procy rdp` escuta em uma porta local livre, abre nela o seu aplicativo de área de trabalho remota e para quando o aplicativo é fechado.

**No Windows**, `procy rdp`, `procy forward` e `procy clients` não precisam de mais nada: não é preciso SSH nem no seu computador nem no dispositivo. Somente `procy ssh` e `procy scp` usam o cliente OpenSSH do Windows; se ele não estiver instalado, eles explicam como adicioná-lo (Configurações → Sistema → Recursos opcionais → Cliente OpenSSH).

`procy rsync` e `procy sshfs` estão disponíveis no Linux e no macOS.

## Direto para o dispositivo {#straight-to-the-device}

Normalmente os dados passam pelo servidor Procy, criptografados até o dispositivo. Eles também podem ir direto do seu computador para o dispositivo, sem o servidor no meio, criptografados com as mesmas chaves. Nesse caso, eles não contam como tráfego da sua organização:

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | O que faz |
| --- | --- |
| `relay` | Pelo servidor Procy. |
| `direct-first` | Direto onde as redes permitem; caso contrário, pelo servidor. |
| `direct` | Somente direto. Se isso não for possível, o `procy` para com o código de saída 5 depois de no máximo 15 segundos. |

* Com `direct-first`, a primeira conexão espera até 4 segundos pelo caminho direto, ou um segundo se o dispositivo não foi alcançado diretamente nos últimos tempos. Depois de uma falha, as conexões com esse dispositivo passam pelo servidor durante 2 minutos, sem tentar.
* Funciona com `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` e `connect`. Coloque `--path` antes das outras opções, ou antes do comando. `PROCY_PATH` define isso para todos os comandos.
* Sem nenhum dos dois, vale a escolha da sua organização: **Configurações → Organização → Conexões diretas → Conexões das pessoas**, ou `procy direct path` para administradores. É `relay`, a menos que um administrador tenha mudado. É um padrão, e não uma regra: um comando pode escolher outro caminho, e um `procy` anterior à 1.17.0 sempre passa pelo servidor.
* A primeira linha de um comando diz por qual caminho ele foi.
* Precisa do `procy` 1.17.0, e da versão 0.52.0 do cliente Procy do dispositivo e de um servidor que você mesmo hospeda. A conexão precisa ser uma das criptografadas até o dispositivo.
* O seu acesso conta como sempre: o servidor apresenta as duas pontas, e uma conexão direta termina quando o seu login ou o seu acesso termina.
* Uma conexão direta [continua depois de uma interrupção](#connections-that-go-on-after-a-break) como as outras: diretamente de novo ou, com `direct-first`, pelo servidor se não houver mais um caminho direto.
* O `procy mount` sempre passa pelo servidor, que entra no dispositivo por ele.

O que as redes precisam permitir está em [conexões diretas](/docs/devices/direct-connections/#what-the-network-must-allow).

## A sua própria configuração SSH {#your-own-ssh-configuration}

`procy connect --stdio DEVICE [HOST:]PORT` conecta a sua entrada e saída padrão à porta do dispositivo. Use-o como `ProxyCommand`, por exemplo em `~/.ssh/config`:

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

Assim, `ssh web-01.procy`, `scp`, `rsync -e ssh`, o Git, o VS Code Remote e qualquer outro programa que leia esse arquivo funcionam pelo Procy. `--scheme` apenas dá nome ao serviço na [atividade dos túneis](/docs/remote-access/tunnel-activity/).

`procy connect --check DEVICE PORT` apenas pergunta ao servidor se você pode se conectar e exibe a resposta em JSON.

O `procy connect` termina com um destes códigos de saída:

| Código | Significado |
| --- | --- |
| `0` | concluído |
| `1` | um erro: a rede, um proxy, o login expirou |
| `2` | o servidor ou o dispositivo recusou a conexão; o `procy` não tenta outro caminho |
| `3` | o servidor Procy é antigo demais para isso (veja [servidores mais antigos](#older-servers-and-devices)) |
| `4` | `--end-to-end` foi informado, e a conexão não seria criptografada até o dispositivo |
| `5` | `--path direct` foi informado, e não há conexão direta |

`procy ssh`, `scp`, `rsync` e `sshfs` param com os mesmos códigos `2`, `4` e `5` quando não conseguem se conectar; caso contrário, terminam com o código do `ssh`, `scp`, `rsync` ou `sshfs`.

## Quando o servidor ou o dispositivo fica indisponível por um momento {#when-the-server-or-the-device-is-away-for-a-moment}

O servidor Procy reinicia para uma atualização, e os dispositivos se reconectam de vez em quando. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` e `connect --stdio` esperam enquanto se conectam e avisam isso em uma linha:

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* Eles esperam até 60 segundos, com pausas de 1 a 8 segundos que variam de um computador para outro, para que os computadores de uma organização não voltem todos ao mesmo tempo. Somente a conexão é tentada de novo: nada é enviado duas vezes.
* Um dispositivo que está offline há mais de dois minutos não é esperado.
* Recusas nunca são tentadas de novo: o seu login, o seu acesso, as regras da sua organização, as configurações do dispositivo. A espera nunca relaxa o `--end-to-end` e nunca abre um túnel de porta no lugar.
* `PROCY_CONNECT_WAIT=SECONDS` define a espera, e `PROCY_CONNECT_WAIT=0` a desativa; `procy connect` e `procy forward` também aceitam `--wait SECONDS`. `procy connect --check` responde na hora, a menos que uma dessas opções seja informada.

### Conexões que continuam depois de uma interrupção {#connections-that-go-on-after-a-break}

Uma conexão criptografada do seu computador até o dispositivo continua depois de uma breve interrupção no caminho: um reinício ou atualização do servidor Procy, o balanceador de carga cortando conexões longas, a rede do dispositivo ou do seu computador, ou o seu computador entrando em suspensão por um momento. O dispositivo mantém aberta a sua conexão com o serviço (sshd, Área de Trabalho Remota, um banco de dados) enquanto o `procy` se reconecta sozinho, por qualquer servidor, e os dois lados enviam o que o outro perdeu. O seu programa vê uma pausa, nunca uma lacuna ou uma repetição: o shell é o mesmo, e uma cópia continua de onde parou.

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* Nada é dito sobre uma pausa de menos de 3 segundos; com `--quiet`, nada é dito sobre pausas.
* É preciso ter o servidor 0.42.0, o cliente Procy 0.42.0 no dispositivo e o `procy` 1.13.0, ou versões mais recentes. Com versões mais antigas, ou com um dispositivo que tenha o recurso desativado, as conexões funcionam como antes. `PROCY_RESUME=0` o desativa no `procy`. `PROCY_CONNECT_WAIT` não o altera.
* O dispositivo mantém uma conexão pausada por 90 segundos, a menos que as configurações dele digam outra coisa; o `procy` tenta durante esse tempo e mais 15 segundos, de forma espaçada, para que muitos computadores não voltem ao mesmo tempo.
* Cada nova tentativa é verificada como uma nova conexão: o seu login, o seu acesso, o dispositivo não pausado. Uma recusa encerra a conexão, assim como o encerramento pelo servidor (ao sair da conta, ao perder o acesso, ao atingir o limite de transferência). O dispositivo precisa comprovar a mesma chave de antes, e só o seu `procy` pode continuar a conexão: para isso, ele precisa da chave do seu computador e de um segredo que o servidor nunca vê. Uma tentativa que encontra outra chave não envia nada e conta como falha: as próximas tentativas continuam e, se nenhuma funcionar a tempo, o `procy` avisa que a chave não corresponde.
* Quando você perde o acesso enquanto a conexão está pausada, o dispositivo a encerra. O servidor Procy não pode continuá-la para ninguém.
* Um servidor auto-hospedado pode desativar isso com `resume = false` na seção `[connect]` do `rportd.conf`.
* Ctrl+C, ou o fim do programa, encerra imediatamente uma conexão pausada; o `procy` pede ao dispositivo que feche o lado dele, se conseguir alcançá-lo. Caso contrário, o dispositivo a fecha ao fim do tempo de espera.
* Um reinício do cliente Procy do dispositivo, ou do próprio `procy`, encerra a conexão: ela é então perdida, como descrito abaixo.

Quando uma conexão é perdida depois de ter sido aberta (ela não pôde continuar, ou não é do tipo que pode):

* `procy ssh` em um terminal, sem comando, se reconecta e abre um novo shell, e avisa que é um shell novo. Ele faz isso no máximo três vezes seguidas. Ctrl+C o interrompe.
* `procy ssh` com um comando nunca o executa uma segunda vez. Ele avisa que a conexão foi perdida e que o comando pode ou não ter terminado, e encerra com o código do `ssh` (`255`).
* `procy scp` e `procy rsync` copiam de novo desde o início, no máximo três vezes, a menos que um dos lados seja a entrada ou saída padrão, um pipe ou um arquivo especial.
* `procy forward` e `procy rdp` continuam escutando. A conexão aberta termina; as novas conexões esperam pelo servidor ou pelo dispositivo, e uma que esteja esperando termina assim que o programa dela a fecha.
* `procy sshfs` se reconecta sozinho, e cada nova conexão espera como acima.

## O que as mensagens significam {#what-the-messages-mean}

Ao se conectar, o `procy` informa por qual caminho a conexão vai. Ele diz apenas o que é verdade para essa conexão:

* **"Encrypted from this computer to DEVICE."** O cliente Procy do dispositivo é recente o suficiente, e a conexão é criptografada do `procy` no seu computador até o dispositivo. Os servidores Procy repassam esse tráfego criptografado e não veem o conteúdo.
* **"Encrypted to Procy, and from Procy to DEVICE."** O cliente Procy do dispositivo é mais antigo. A conexão é criptografada do seu computador até o servidor Procy e de lá até o dispositivo; no meio, o servidor pode lê-la, como pode no caso de um túnel.
* **"Not encrypted between this computer and Procy."** Aparece no lugar da segunda frase quando o seu servidor auto-hospedado é acessado por `http://`. Configure-o com `https://`.

O primeiro caso vale somente para `procy forward`, `procy connect` e os comandos construídos sobre eles, até um dispositivo com um cliente recente. Ele não vale para o site (terminal no navegador e área de trabalho remota), para as [unidades](/docs/remote-access/drives/), para túneis de porta nem para dispositivos com um cliente mais antigo.

A [atividade dos túneis](/docs/remote-access/tunnel-activity/) mostra, para cada conexão, quem a abriu e qual dos dois primeiros casos ela era.

### Somente com criptografia até o dispositivo {#only-encrypted-to-the-device}

Para recusar qualquer conexão que não seria criptografada até o dispositivo, adicione `--end-to-end`, ou defina `PROCY_END_TO_END=1` para todos os comandos:

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

O `procy` então para com o código de saída 4 antes de enviar qualquer coisa, e nunca recorre a um túnel de porta.

## Servidores e dispositivos mais antigos {#older-servers-and-devices}

* **Um dispositivo com um cliente Procy mais antigo** continua funcionando: a conexão é feita como para um túnel, e o `procy` diz "Encrypted to Procy, and from Procy to DEVICE." Atualize o cliente no dispositivo para mudar isso. Como em um túnel, quando o seu lado de uma conexão assim para de enviar, o dispositivo encerra a conexão nos dois sentidos: um programa que para de enviar e depois espera o restante da resposta pode não recebê-la inteira. SSH, `scp` e `rsync` não são afetados.
* **Enquanto os servidores Procy estão sendo atualizados**, uma conexão pode aparecer como "Encrypted to Procy, and from Procy to DEVICE." por alguns minutos, e o `--end-to-end` para com "The Procy server is being updated. Try again in a few minutes."
* **Um servidor Procy mais antigo** não consegue fazer conexões por meio do seu login. `procy forward`, `ssh`, `scp`, `rsync`, `sshfs` e `rdp` abrem então um [túnel sob demanda](/docs/remote-access/on-demand-tunnels/) aberto somente para o seu endereço, como faziam antes, e avisam: "This Procy server can't connect through a sign-in yet; using a tunnel." Com `--end-to-end`, eles param. Se a sua organização tiver as portas públicas desativadas, esse túnel não existe: eles param com "This Procy server can't connect through a sign-in, and public ports are off in your organization. Ask an administrator."
* **Uma conexão recusada** (sem acesso, o dispositivo está offline, o `tunnel_allowed` do dispositivo não inclui a porta) nunca é tentada de novo por outro caminho.

## Com as portas públicas desativadas {#with-public-ports-off}

O `procy` não precisa de nenhuma porta pública. Quando a sua organização desativa as [portas públicas](/docs/hosted/organizations/#public-ports), `procy forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` e `rdp` continuam funcionando como antes, assim como o [`procy mount`](/docs/remote-access/drives/) e o site.

Somente o `procy tunnel` abre uma porta pública. Com as portas desativadas, ele para com o código de saída 2 e diz o que usar:

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

Para uma lista de IPs que a organização exige, ou uma lista ampla demais, ele exibe a mensagem do servidor. UDP precisa de uma porta pública: o `procy forward` transporta somente TCP.

## Dispositivos que recusam {#devices-that-refuse}

Um dispositivo pode recusar algumas conexões no seu `rport.conf` (veja [o que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). O `procy` então para com o código de saída 2 e a mensagem do servidor, e não tenta nenhum outro caminho:

* **Um dispositivo que não aceita o procy das pessoas:** "NAME doesn't accept connections from people's procy (its [connections] accept_people setting)." Nada no `procy` o alcança. Use o site, se o dispositivo o aceitar.
* **Um dispositivo que não aceita conexões feitas pelo servidor** ainda aceita `procy forward`, `ssh` e `rdp`, criptografados do seu computador até o dispositivo. Uma conexão que não pôde ser criptografada até o dispositivo é recusada.

## Proxies {#proxies}

O `procy` alcança o servidor por um proxy HTTPS quando você define um:

* `HTTPS_PROXY` (ou `HTTP_PROXY`), por exemplo `http://proxy.example.com:3128`, com `user:password@` se o proxy exigir. `NO_PROXY` lista os hosts a alcançar sem o proxy. Os nomes funcionam em maiúsculas ou minúsculas.
* No Windows, sem essas variáveis, é usado o proxy definido nas Opções da Internet. A configuração automática (scripts PAC, WPAD) não é suportada: defina `HTTPS_PROXY`.
* O proxy precisa permitir conexões WebSocket com o seu servidor Procy.
* Um proxy que inspeciona TLS apresenta o seu próprio certificado. Adicione o certificado da CA dele ao repositório de certificados do seu computador, ou aponte `PROCY_CA_FILE` para ele (um arquivo PEM, com um ou mais certificados).

## Scripts e tokens de API {#scripts-and-api-tokens}

Com um [token de API](/docs/api-and-cli/api-authentication/) em vez de um login, defina `PROCY_HOST` e `PROCY_CREDENTIALS` como descrito em [procy-cli](/docs/api-and-cli/cli/#with-an-api-token). O token precisa do escopo **Leitura + escrita**: tokens somente leitura não conseguem se conectar.

## Limites {#limits}

* Cada conexão é uma conexão HTTPS (um WebSocket) com o servidor. No Procy hospedado, o balanceador de carga a encerra após 24 horas; o `procy forward` continua escutando, e a próxima conexão é uma nova.
* Somente TCP. Para UDP, use um [túnel de porta](/docs/remote-access/managing-tunnels/), onde a sua organização permitir portas públicas.
* O seu computador precisa da porta 443 de saída até o servidor Procy, e nada mais, a menos que os dados vão [direto para o dispositivo](#straight-to-the-device). Veja os [requisitos de rede](/docs/hosted/network-requirements/).
