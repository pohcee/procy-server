---
title: "Túneis entre dispositivos"
weight: 11
slug: tunnels-between-devices
source_hash: 16e87d839d4aad681313a2852186851cfa7b4e728fe884dbe9b1f55e28832263
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Os túneis entre dispositivos são novidade. Com a versão 0.46.0 ou mais recente do cliente Procy nos dois dispositivos, e do servidor Procy, se você mesmo o hospeda, você os configura só no Procy. Clientes a partir da 0.33.0 também funcionam, mas precisam de [linhas no seu `rport.conf`](#lines-in-rportconf).
{{< /hint >}}

Um túnel entre dispositivos permite que uma máquina que não consegue executar o Procy, como um terminal de depósito ou um controlador, alcance **um** serviço em outro local. A máquina se conecta a um endereço em um dispositivo próximo. A conexão sai em um segundo dispositivo, que a repassa ao serviço.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Nome | O que é |
| --- | --- |
| **Dispositivo de entrada** | o dispositivo onde o túnel começa: ele escuta as máquinas da LAN |
| **Dispositivo de saída** | o dispositivo que se conecta ao destino |
| **Destino** | o único `host:port` ao qual o túnel leva, visto a partir do dispositivo de saída |
| **Origens permitidas** | os endereços das máquinas da LAN que podem usar o túnel |

A máquina da LAN não precisa de software, VPN nem senha. Você só lhe dá outro endereço ao qual se conectar. Um túnel entre dispositivos transporta qualquer protocolo TCP sem alterá-lo, e somente TCP. Os dois dispositivos precisam estar na mesma organização.

O `rport.conf`, o `rportd.conf` e a API chamam esses túneis de *doors*: `[doors]`, `[[doors.entry]]`, `/doors`.

Para alcançar um dispositivo a partir do seu próprio computador, use um [túnel até um dispositivo](/docs/remote-access/managing-tunnels/) ou o [`procy`](/docs/remote-access/connecting-with-procy/). Para um exemplo completo, leia esta página primeiro e depois [Um aplicativo através de um túnel](/docs/remote-access/tcp-tunnel/).

## O que é criptografado {#what-is-encrypted}

Os servidores Procy repassam esse tráfego criptografado e não veem o conteúdo. Com o [Caminho dos dados](#how-the-data-goes), ele também pode ir direto de dispositivo a dispositivo, criptografado da mesma forma. O Procy não criptografa as outras duas partes do caminho: da máquina da LAN até o dispositivo de entrada, e do dispositivo de saída até o destino.

| Parte do caminho | Criptografada |
| --- | --- |
| Máquina da LAN → dispositivo de entrada | somente se o aplicativo fizer isso |
| Dispositivo de entrada → Procy → dispositivo de saída | sim, com TLS 1.3 de dispositivo a dispositivo |
| Dispositivo de saída → destino | somente se o aplicativo fizer isso |

Mantenha curtas as duas partes sem criptografia:

* **Execute o cliente do dispositivo de saída na própria máquina de destino**, com um destino como `127.0.0.1:11112`. Assim, essa parte nunca sai da máquina.
* **Coloque o dispositivo de entrada no mesmo switch ou VLAN que a máquina da LAN.** Se a máquina que envia puder executar o cliente Procy, faça dela o dispositivo de entrada e escute em `127.0.0.1`.

O servidor vê qual túnel é usado, o endereço de origem, os horários e o número de bytes.

### O que isso não cobre {#what-this-doesnt-cover}

Um túnel entre dispositivos protege o tráfego que passa por ele. Ele não fecha as outras formas de entrar nos dois dispositivos. Alguém que controla o servidor Procy, ou a conta de um administrador, poderia usar estas:

* **Comandos, scripts e recebimento de arquivos**, onde estiverem ativados. Eles rodam com o mesmo usuário que o cliente, então poderiam ler a chave do dispositivo ou alterar a configuração dele.
* **Logins salvos.** Um login SSH ou do Windows salvo no Procy, ou usado por meio dele, abre o próprio dispositivo.
* **Túneis até o dispositivo e outras conexões** com o mesmo destino, se o dispositivo os aceitar.
* **Atualizações do cliente** que chegam pelo Procy.
* **O próprio túnel.** O Procy informa aos dispositivos aonde um túnel leva, então essa pessoa poderia alterar o destino dele ou levá-lo a outro dispositivo.

Para fechá-las, faça isto nos **dois** dispositivos:

1. Desative o que você não precisa e recuse outras conexões no `rport.conf`:

   ```toml
   [remote-commands]
     enabled = false
   [remote-scripts]
     enabled = false
   [file-reception]
     enabled = false
   [connections]
     accept_from_server = false
     accept_people = false
   ```

   Altere essas seções onde elas já existirem no arquivo; uma seção só pode aparecer uma vez. Os túneis entre dispositivos continuam funcionando com tudo isso desativado. O terminal, a área de trabalho remota, as unidades, os túneis até o dispositivo e o `procy` não.
2. Fixe o túnel no arquivo: coloque `from_server = false` em `[doors]` e adicione as [linhas](#lines-in-rportconf) do túnel. Assim, o Procy não consegue nem abrir outro túnel entre dispositivos ali nem levar este a outro lugar. Com os comandos ou as conexões desativados, como acima, `false` é o padrão.
3. Se você mantiver as conexões ativadas, defina `tunnel_allowed` com uma lista que deixe de fora o destino do túnel. Ela não se aplica aos túneis que têm linhas.
4. Exclua do Procy os logins salvos do dispositivo.
5. Leia as chaves dos dispositivos nos próprios dispositivos, como em [ler as chaves dos dispositivos](#read-the-device-keys).
6. Instale as atualizações do cliente no próprio dispositivo.

## Configurar um túnel entre dispositivos {#set-up-a-tunnel-between-devices}

{{< anchor "set-up-a-door" "1-prepare-the-server-and-the-devices" >}}

Você precisa ser **administrador** no Procy. Você informa o túnel uma vez, no Procy, e o Procy o configura nos dois dispositivos. Não há nada a editar nem a reiniciar neles.

Os exemplos usam um dispositivo de entrada `warehouse-gateway` com o endereço `192.0.2.20`, máquinas da LAN em `192.0.2.0/28` e um dispositivo de saída `erp-gateway` que roda na máquina de destino.

### 1. Atualizar os dois clientes {#1-update-both-clients}

[Atualize o cliente](/docs/devices/client-pairing/#updating-clients) nos dois dispositivos para a versão 0.46.0 ou mais recente. Não há nada a ativar. Se não for possível atualizar um dispositivo, ou se o `rport.conf` dele desativar os comandos ou as conexões a partir do Procy, ele precisa de [linhas no seu `rport.conf`](#lines-in-rportconf); a página do túnel no Procy avisa isso.

### 2. Criar o túnel no Procy {#2-create-the-tunnel-in-procy}

{{< anchor "2-create-the-door-in-procy" >}}

Abra **Túneis**, escolha **Novo túnel** e faça-o começar em um endereço de um dispositivo. Informe:

* **Nome**: de 1 a 100 caracteres.
* **Dispositivo de entrada**, **endereço** e **porta**: um dos endereços IP do próprio dispositivo e uma porta livre, por exemplo `192.0.2.20` e `11112`. Nomes não são aceitos aqui.
* **Origens permitidas**: pelo menos um endereço ou rede, por exemplo `192.0.2.31` ou `192.0.2.0/28`. Para um túnel que escuta em `127.0.0.1`, use `127.0.0.1`. Redes maiores que `/8` (IPv4) ou `/32` (IPv6) são recusadas.
* **Dispositivo de saída**, **destino** e **porta**: por exemplo `127.0.0.1` e `11112`. Um nome de host é permitido como destino; o dispositivo de saída o resolve. Se o dispositivo de saída tiver uma lista `tunnel_allowed` no seu `rport.conf`, ela precisa permitir o destino.

Na API e no `rport.conf`, o endereço e a porta formam um único valor, com os endereços IPv6 entre colchetes: `[2001:db8::20]:11112`.

* **Caminho dos dados**: pelo servidor do Procy, a menos que você escolha outra coisa. Veja [abaixo](#how-the-data-goes).

Os dispositivos recebem o túnel em segundos. Você também pode criá-lo [pela API](#api).

Se muitos dispositivos precisam do mesmo túnel, configure-o uma vez em um [perfil de
dispositivos](/docs/devices/device-profiles/#tunnels): o Procy cria então um para cada um dos dispositivos dele, também para os
que entrarem depois.

### 3. Deixar o dispositivo de entrada escutar {#3-let-the-entry-device-listen}

{{< anchor "5-let-the-entry-device-listen" >}}

O sistema operacional do dispositivo de entrada ainda pode barrar as máquinas da LAN. Se você puder executar comandos no dispositivo pelo Procy, pode fazer este passo por lá.

**Windows: libere o firewall** no dispositivo de entrada, somente para a porta do túnel e as máquinas da LAN. No PowerShell como Administrador:

```powershell
New-NetFirewallRule -DisplayName 'Procy tunnel 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux:** se o dispositivo de entrada tiver um firewall, permita o mesmo nele.

**Linux com uma porta abaixo de 1024**, como a 515: o cliente não roda como root, então o systemd precisa permitir isso. Execute `sudo systemctl edit rport` e adicione:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Depois, reinicie o cliente: `sudo systemctl restart rport`. O Windows não precisa desse passo.

O dispositivo de saída não precisa de nenhuma porta aberta, nem o servidor Procy: os túneis entre dispositivos também funcionam quando a sua organização tem as [portas públicas](/docs/hosted/organizations/#public-ports) desativadas.

### 4. Verificar o túnel {#4-check-the-tunnel}

{{< anchor "7-check-the-door" "7-check-the-tunnel" >}}

1. O status do túnel no Procy é **listening**. Se não for, veja [status](#status).
2. Conecte a máquina da LAN ao endereço do dispositivo de entrada, aqui `192.0.2.20:11112`. Para testar apenas a porta a partir de uma máquina Windows entre as origens permitidas:

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   Isso mostra que o dispositivo de entrada responde, não que o destino responde.
3. Veja a conexão na [atividade dos túneis](/docs/remote-access/tunnel-activity/). `allowed` significa que o dispositivo de saída alcançou o destino.

## Caminho dos dados {#how-the-data-goes}

Os dados de um túnel podem ir direto do dispositivo de entrada para o dispositivo de saída, sem o servidor Procy no meio. Muitas vezes isso é mais rápido, e não conta como tráfego da sua organização. Escolha isso no formulário do túnel:

| Opção | O que faz |
| --- | --- |
| **Pelo servidor do Procy** | Como sempre. Funciona em qualquer rede que deixe os dispositivos alcançarem o Procy. |
| **Diretamente quando possível** | Direto onde as duas redes permitem; caso contrário, pelo servidor Procy. |
| **Somente diretamente** | Nunca pelo servidor Procy. Onde as redes não permitem, as conexões são recusadas. |

Os dois dispositivos precisam do cliente Procy 0.52.0, e o servidor também, se você mesmo o hospeda. Nada é configurado nos dispositivos. A primeira conexão demora um pouco mais enquanto os dois se encontram: com **Diretamente quando possível**, no máximo 4 segundos, e depois ela passa pelo servidor. Se não houve um caminho direto, a próxima tentativa é depois de 2 minutos. Uma conexão aberta continua no caminho em que começou; quando uma conexão direta cai, o aplicativo precisa se conectar de novo.

A página do túnel e o **Mapa** mostram quantas das conexões abertas são diretas. O que as redes precisam permitir, e como verificar isso, está em [conexões diretas](/docs/devices/direct-connections/).

## Linhas no rport.conf {#lines-in-rportconf}

Pule esta seção quando a página do túnel no Procy não pedir nada nos dispositivos. Um dispositivo precisa de algumas linhas para cada um dos seus túneis quando:

* o cliente dele é anterior à 0.46.0 e não pode ser atualizado;
* o `rport.conf` dele tem `[remote-commands] enabled = false` ou `[connections] accept_from_server = false`. Ele então não recebe túneis entre dispositivos do Procy, a menos que você adicione `from_server = true` em `[doors]`;
* o `rport.conf` dele permite só determinados comandos, com valores próprios de `allow`, `deny` ou `order` em `[remote-commands]`, e os scripts estão desativados. Nesse caso vale o mesmo;
* você quer fixar os túneis dele no arquivo, para que o Procy não possa alterá-los. Adicione `from_server = false` em `[doors]`:

  ```toml
  [doors]
    from_server = false
  ```

Um dispositivo assim usa somente os túneis que estão tanto nas linhas dele quanto no Procy. Nem por isso o outro dispositivo do túnel precisa de linhas. A página do túnel mostra as linhas, já preenchidas, para cada dispositivo que precisa delas.

Quando um cliente é atualizado para a 0.46.0 ou mais recente e recebe os túneis do Procy, você pode deixar as linhas dele onde estão. Vale então o que o Procy diz, com duas exceções: o `sources` nas linhas continua deixando entrar somente essas máquinas, e os destinos em `[[doors.exit]]` continuam permitidos mesmo que `tunnel_allowed` os deixe de fora.

### Ler as chaves dos dispositivos {#read-the-device-keys}

{{< anchor "3-read-both-device-keys" >}}

Cada dispositivo tem a sua própria chave. As linhas do Procy já contêm a impressão digital da chave do outro dispositivo. Compare-a com a que o outro dispositivo exibe, para não ter que confiar no servidor para isso.

No Linux:

```shell
sudo rport --print-device-key -c /etc/rport/rport.conf
```

No Windows, no PowerShell como Administrador:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-device-key -c 'C:\Program Files\rport\rport.conf'
```

Ele exibe uma linha que começa com `SHA256:`. A chave do dispositivo de **saída** vai no arquivo do dispositivo de **entrada** (`exit_key`), e a chave do dispositivo de **entrada**, no arquivo do dispositivo de **saída** (`entry_keys`).

Se todas as linhas começarem com `#` e a chave for `SHA256:…`, o Procy ainda não conhece a chave do outro dispositivo. Coloque ali a chave exibida e remova o primeiro `#` de cada linha, ou conecte o outro dispositivo uma vez com um cliente 0.33.0 ou mais recente e copie as linhas de novo.

### Adicionar as linhas {#add-the-lines}

{{< anchor "4-add-the-lines-on-each-device" >}}

Edite `/etc/rport/rport.conf` no Linux. No Windows, abra o arquivo pelo PowerShell como Administrador:

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

No dispositivo de **entrada**, adicione ao final do arquivo:

```toml
[[doors.entry]]
  # túnel do depósito ao ERP, até o dispositivo de saída erp-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of erp-gateway>'
  sources = ['192.0.2.0/28']
```

No dispositivo de **saída**:

```toml
[[doors.exit]]
  # túnel do depósito ao ERP, a partir do dispositivo de entrada warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']
```

As linhas bastam: elas ativam os túneis entre dispositivos para esse cliente. Adicione as linhas de outros túneis abaixo delas.

Um valor errado nessas linhas não impede o cliente de rodar. Ele passa a funcionar sem nenhum túnel entre dispositivos, e o status do túnel e o log do cliente indicam o erro.

#### Clientes da versão 0.33.0 {#clients-of-version-0330}

Um cliente 0.33.0 só usa as linhas com esta seção acima delas:

```toml
[doors]
  enabled = true
```

**`[doors]` só pode aparecer uma vez no arquivo.** Com uma segunda, o cliente não consegue ler o arquivo e não inicia, e o dispositivo fica offline até você corrigir o arquivo no dispositivo. As versões posteriores continuam funcionando com a seção. Nelas, `enabled = false` desativa todos os túneis entre dispositivos nesse dispositivo, quaisquer que sejam as linhas do arquivo.

### Reiniciar o cliente {#restart-the-client}

{{< anchor "6-restart-both-clients" >}}

No Linux com systemd:

```shell
sudo systemctl restart rport
```

No Windows, no PowerShell como Administrador:

```powershell
Restart-Service rport
```

## Status {#status}

É mostrado o primeiro que se aplica, com um detalhe que indica o dispositivo ou a configuração.

| Status | O que fazer |
| --- | --- |
| `listening` | Nada. O dispositivo de entrada está escutando, e o dispositivo de saída o deixa entrar. O Procy não testa o destino. |
| `degraded` | Um túnel com [vários dispositivos](#failover-several-entry-or-exit-devices) funciona, mas pelo menos um dos seus dispositivos não. O detalhe, e o estado de cada dispositivo, dizem qual. |
| `disabled` | O túnel está desativado no Procy. Ative-o. |
| `entry_offline`, `exit_offline` | O dispositivo não está conectado ao Procy. Veja [o cliente não inicia](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Atualize o cliente nesse dispositivo para a versão 0.33.0 ou mais recente. Se o detalhe disser que o servidor está sendo atualizado, apenas aguarde. |
| `entry_no_key`, `exit_no_key` | O cliente não consegue usar o seu `device.key`. O log dele diz o motivo, por exemplo que outros usuários conseguem ler o arquivo. |
| `entry_not_configured`, `exit_not_configured` | O dispositivo não recebe o túnel do Procy, e o `rport.conf` dele não tem [as linhas](#lines-in-rportconf), não corresponde ou tem um valor errado. Ou o `tunnel_allowed` no dispositivo de saída não permite o destino. O detalhe diz qual. Atualize o cliente ou corrija o arquivo, e depois reinicie o cliente. |
| `address_in_use` | Outro programa no dispositivo de entrada usa a porta. Pare-o ou escolha outra porta. Veja abaixo. |
| `error` | O dispositivo de entrada não consegue escutar. O detalhe diz o motivo. Veja abaixo. |

`listening` com um detalhe: o `sources` no dispositivo de entrada deixa entrar menos máquinas do que o túnel.

Se o destino for um nome de host, o status não verifica o `tunnel_allowed`. As conexões que essa lista não permite falham com `not_configured`.

Em um detalhe, as configurações são contadas a partir de 0: `doors.exit[1]` é o segundo `[[doors.exit]]`.

Depois que você libera uma porta que estava em uso, o cliente tenta de novo em até 5 minutos, ou na hora, quando você desativa e reativa o túnel no Procy.

Detalhes de `error`:

* `permission denied`: uma [porta abaixo de 1024](#3-let-the-entry-device-listen) no Linux.
* `cannot assign requested address`: o dispositivo de entrada não tem esse endereço IP.
* `hasn't answered for this tunnel yet`: aguarde um momento e olhe de novo.
* `couldn't ask the node of the entry device`: o servidor está sendo atualizado, ou quem o administra precisa olhar o log dele.

### O cliente não inicia {#the-client-doesnt-start}

O cliente não consegue ler o seu `rport.conf`, por exemplo porque uma seção como `[doors]` aparece duas vezes. Ele indica a linha ou a configuração.

No Linux com systemd:

```shell
sudo journalctl -u rport -n 20
```

No Windows, inicie o cliente manualmente no PowerShell como Administrador. Ele exibe o erro e termina:

```powershell
& 'C:\Program Files\rport\rport.exe' -c 'C:\Program Files\rport\rport.conf'
```

Se ele continuar rodando, o arquivo está correto: pare-o com Ctrl+C e execute `Start-Service rport`.

## Quando uma conexão falha {#when-a-connection-fails}

A máquina da LAN só vê que a conexão foi fechada ou recusada. O motivo está na [atividade dos túneis](/docs/remote-access/tunnel-activity/), por extenso, e nos logs dos dois clientes. A API retorna os valores desta tabela.

| O que a máquina da LAN vê | Motivo na atividade dos túneis | O que aconteceu |
| --- | --- | --- |
| Conexão recusada | nenhuma entrada | O dispositivo de entrada não está conectado ao Procy, ou o túnel está desativado ou não foi configurado. |
| Conexão fechada | `source not allowed` | O endereço não é uma origem permitida. Essas entradas aparecem em cerca de um minuto, agrupadas. |
| Conexão fechada | `exit_offline` | O dispositivo de saída não está conectado. |
| Conexão fechada | `exit_needs_update` | O cliente do dispositivo de saída é antigo demais, ou o servidor estava sendo atualizado. O status do túnel diz qual. |
| Conexão fechada | `exit_not_ready` | O dispositivo de saída não recebe túneis do Procy e não tem linhas para eles, está com eles desativados ou não consegue usar a sua chave. O status do túnel diz qual. |
| Conexão fechada | `unreachable` | O destino recusou a conexão ou não respondeu em 10 segundos. |
| Conexão fechada | `wrong_key` | A chave do dispositivo de saída não é a que o dispositivo de entrada espera: a do `exit_key` nas linhas dele, ou a do Procy. |
| Conexão fechada | `exit_unknown` | O dispositivo de entrada pediu um dispositivo de saída que o túnel não tem (mais). |
| Conexão fechada | `not_configured` | O dispositivo de saída não deixa o dispositivo de entrada alcançar esse destino: o `tunnel_allowed` o deixa de fora, ou um dispositivo com linhas não tem nenhum `[[doors.exit]]` com esse destino e a chave do dispositivo de entrada. |
| Conexão fechada | `no_direct_connection` | O túnel vai [somente diretamente](#how-the-data-goes), e as duas redes não permitem isso. Veja [conexões diretas](/docs/devices/direct-connections/#what-the-network-must-allow). |
| Conexão fechada | `door limit: …` | O túnel atingiu um [limite](#limits). |
| Conexão fechada | `the organization's transfer limit` | A organização atingiu o seu [limite de transferência](/docs/hosted/billing-and-usage/). |

**O status é `listening`, mas uma máquina é recusada:** o endereço dela precisa estar permitido no Procy **e**, se o dispositivo de entrada tiver linhas, no `sources` delas. O status indica a diferença quando o `sources` é a lista mais restrita.

## Alterar, desativar ou excluir um túnel {#change-turn-off-or-delete-a-tunnel}

{{< anchor "change-turn-off-or-delete-a-door" >}}

As alterações no Procy têm efeito em segundos, sem reinício:

* **Desativar ou excluir um túnel, ou alterar o seu endereço, destino ou dispositivos** encerra as suas conexões abertas.
* **Remover uma origem permitida** encerra as conexões dessa origem.
* **Em um dispositivo com [linhas](#lines-in-rportconf)**, altere também as linhas e reinicie o cliente dele: para outro endereço ou destino, e para uma nova origem permitida se as linhas tiverem `sources`. Remova as linhas de um túnel excluído.
* **No Windows**, altere a regra de firewall do dispositivo de entrada para outra porta ou uma nova origem permitida.
* **Mover um dispositivo para outra organização** não é possível enquanto um túnel entre dispositivos o usar. Exclua esses túneis primeiro,
  ou tire o dispositivo do [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) de onde eles vêm.

As alterações ficam no log de auditoria como `client.door`, com os valores antigos e novos. Excluir um dispositivo do Procy exclui os túneis entre dispositivos dos quais ele é o único dispositivo de entrada ou o único dispositivo de saída. De um túnel que tem outros dispositivos com o mesmo papel, ele é apenas removido; quando era o primeiro, o seguinte toma o seu lugar. A caixa de diálogo lista as duas coisas antes de você confirmar, e o log de auditoria tem cada alteração.

Com `purge_disconnected_clients` ativado, um dispositivo que é dispositivo de entrada ou de saída de um túnel nunca é removido por ficar offline por mais tempo que `keep_disconnected_clients`: ele fica na lista de dispositivos até você excluí-lo. Enquanto ele ficar offline por esse tempo, não conta para o limite de dispositivos de uma organização em um cluster Postgres e, quando se conectar de novo, é admitido como um dispositivo novo: uma organização no limite de dispositivos o recusa. Tenha isso em mente para um dispositivo de saída de reserva que fica desligado por muito tempo: deixe espaço para ele abaixo do limite, ou exclua os dispositivos que você não usa mais.

Um túnel que vem de um [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) informa isso na página dele. Altere-o
ou remova-o no perfil.

## Failover: vários dispositivos de entrada ou de saída {#failover-several-entry-or-exit-devices}

{{< hint type=important >}}
**As novas conexões continuam, as abertas caem.** Quando um dispositivo de um túnel falha, as conexões abertas por ele terminam. O aplicativo da máquina da LAN precisa se conectar de novo; a nova conexão passa por um dispositivo que funciona. O Procy nunca envia um byte duas vezes: uma conexão que passa para outro dispositivo de saída ainda não enviou nada.
{{< /hint >}}

Um túnel pode ter até 8 dispositivos de entrada e até 8 dispositivos de saída. Isso exige a versão 0.36.0 ou mais recente do cliente em todos os dispositivos, e do servidor, se você mesmo o hospeda. Um dispositivo de entrada mais antigo continua funcionando, mas somente pelo primeiro dispositivo de saída: o status do túnel fica então `degraded` e o indica.

### Vários dispositivos de saída {#several-exit-devices}

O dispositivo de entrada tenta os dispositivos de saída na ordem do túnel. Ele passa para o seguinte quando um dispositivo de saída não está conectado, recusa, não consegue alcançar o destino ou não responde em 12 segundos. Um dispositivo de saída que falhou é tentado por último por um tempo (de 5 segundos a um minuto), para que as novas conexões não esperem por ele a cada vez. Enquanto um dispositivo de saída deixar uma conexão sem resposta por mais de 3 segundos, as novas conexões tentam os outros primeiro.

Medido em um teste: quando o primeiro dispositivo de saída para, ou o destino dele recusa, as novas conexões não percebem. Quando o destino dele ou a conexão dele com o Procy fica em silêncio, as conexões que já esperam por ele levam cerca de 10 segundos a mais, e as novas vão para o dispositivo de saída seguinte depois de 3 segundos. Nenhuma conexão falhou em nenhum dos casos.

Quando todos falham, uma nova conexão espera enquanto a interrupção é recente: o dispositivo de entrada tenta de novo por até 30 segundos. Um dispositivo de saída que está fora do ar há mais tempo que `reconnect_grace` (30 segundos) recebe uma tentativa por conexão, e a conexão é então fechada na hora, como sem failover. No máximo tantas conexões de um túnel quanto o seu limite de conexões abertas (100) esperam ao mesmo tempo; as demais são recusadas na hora, e a atividade as mostra como recusadas.

Para tirar um dispositivo de saída de um túnel, remova-o no Procy. Os dispositivos de entrada param de usá-lo na hora, mesmo que as linhas deles ainda tenham a chave dele; retire a chave de lá depois.

Nos exemplos abaixo, um aplicativo mais antigo na LAN alcança um banco de dados na porta 5432 por meio de dois dispositivos de saída no local do banco de dados. Adicione os dois dispositivos de saída ao túnel no Procy; é só isso.

Somente em dispositivos com [linhas](#lines-in-rportconf), cada dispositivo de saída precisa do destino e das chaves de **todos** os dispositivos de entrada, e cada dispositivo de entrada lista as chaves de todos os dispositivos de saída: `exit_key` para o primeiro, `exit_keys` para os outros. As linhas que o Procy mostra para cada dispositivo já as têm.

```toml
[[doors.entry]]
  listen    = '192.0.2.20:5432'
  target    = '127.0.0.1:5432'
  exit_key  = 'SHA256:…'                # o primeiro dispositivo de saída
  exit_keys = ['SHA256:…']              # os outros, em ordem
  sources   = ['192.0.2.0/28']
```

### Vários dispositivos de entrada {#several-entry-devices}

As máquinas da LAN se conectam a um único endereço. Algo no local precisa mover esse endereço para um dispositivo de entrada que funcione. O Procy não move endereços; ele informa à ferramenta que faz isso se o dispositivo de entrada está pronto:

```shell
rport --doors-health -c /etc/rport/rport.conf
```

Ele exibe `ok` e sai com 0 quando o cliente está rodando, está conectado ao Procy e escuta nos endereços dos seus túneis; caso contrário, escreve o motivo na saída de erro padrão e sai com 1. Durante 10 segundos depois que a conexão com o Procy foi fechada, ele ainda sai com 0 enquanto o cliente mantém os endereços: quando o Procy reinicia, todos os dispositivos de entrada perdem a conexão ao mesmo tempo, e o endereço não deve mudar de lugar.

Quando um túnel tem vários dispositivos de entrada, cada cliente escuta no endereço assim que ele passa para o dispositivo. Se um dispositivo de entrada tiver algum túnel com um endereço compartilhado assim, somente esses túneis contam para a verificação. Em um dispositivo com [linhas](#lines-in-rportconf), a entrada indica isso com `shared_address = true`:

```toml
[[doors.entry]]
  listen         = '192.0.2.20:5432'   # o endereço compartilhado
  target         = '127.0.0.1:5432'
  exit_key       = 'SHA256:…'
  shared_address = true
```

#### Linux: keepalived {#linux-keepalived}

Em dois dispositivos de entrada Linux com o [keepalived](https://www.keepalived.org/), na mesma rede que as máquinas da LAN, use o mesmo `/etc/keepalived/keepalived.conf` nos dois:

```text
global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    192.0.2.20/24
  }
  track_script {
    procy_tunnels
  }
}
```

Use os caminhos, a interface e um `virtual_router_id` livre da sua rede. O `rport --doors-health` lê o diretório de dados do cliente a partir do `rport.conf` indicado por `-c`. O keepalived só executa a verificação se o programa `rport` pertencer ao root e ninguém mais puder alterá-lo, como o instalador o deixa.

Como isso se comporta, conforme medido em um teste com essa configuração:

* O dispositivo que tem o endereço e para de funcionar perde a prioridade, e o outro assume o endereço: as novas conexões falham por 6 a 10 segundos quando o cliente para, cerca de 4 segundos quando o dispositivo inteiro trava ou desliga, e cerca de 20 segundos quando a conexão dele com o Procy para de responder sem se fechar (15 segundos para perceber, e depois a troca).
* Quando ele volta a funcionar, não retoma o endereço: os dois têm a mesma prioridade, então o endereço só muda quando o dispositivo que o tem falha. As conexões abertas não são cortadas uma segunda vez.
* A exceção é um dispositivo que congelou por inteiro e continua depois, como uma máquina virtual pausada: ele ainda acredita que tem o endereço. Se o endereço IP próprio dele for o mais alto dos dois, ele retoma o endereço compartilhado, e as conexões abertas terminam de novo.
* Quando só o cliente congela e o dispositivo continua, as novas conexões ficam paradas por até 20 segundos antes de o endereço mudar.
* Quando os dois dispositivos perdem o Procy ao mesmo tempo, por exemplo enquanto o Procy reinicia, a verificação continua boa por 10 segundos, então o endereço fica onde está. Nesse meio-tempo, as novas conexões esperam e depois continuam (até cerca de 8 segundos no teste, nenhuma falhou). Se o Procy ficar fora por mais tempo, os dois perdem prioridade, e o endereço vai para o que voltar primeiro; as conexões que esperavam no outro dispositivo falham.

#### Windows {#windows}

Nada no Windows precisa de SSH para isso. Escolha uma destas opções:

* **Dois pequenos dispositivos de entrada Linux** (máquinas virtuais bastam) com o keepalived como acima, ao lado das máquinas Windows. Os dispositivos de saída podem ser Windows.
* **Um cluster de failover do Windows**: adicione o cliente Procy (serviço `rport`) como uma função de *Serviço Genérico*, com um *ponto de acesso para cliente* que tenha o endereço compartilhado. O cluster move o endereço e inicia o serviço no outro nó. Adicione os dois nós ao túnel como dispositivos de entrada.
* **Um aplicativo que conhece dois destinos**: dê a cada dispositivo de entrada o seu próprio endereço e túnel, e informe os dois endereços no aplicativo.

### Reinícios e atualizações do Procy {#restarts-and-updates-of-procy}

Um cliente mantém os endereços dos seus túneis por 30 segundos depois de perder a conexão com o Procy. Nesse meio-tempo, ele aceita novas conexões e as atende assim que estiver conectado de novo; as conexões abertas naquele momento terminam. Defina `reconnect_grace` em `[doors]` (de `0s` a `5m`; `0s` para de escutar na hora, como antes).

O cliente não lê nada de uma conexão que está segurando, então não percebe quando o aplicativo desiste dela nesse meio-tempo: uma conexão assim ainda ocupa um dos lugares do túnel para conexões em espera e, quando o cliente estiver conectado de novo, ela é estabelecida por um dispositivo de saída como as outras, então o destino pode ver uma conexão que termina na hora, sem dados.

Em um dispositivo de entrada de um túnel com vários dispositivos de saída ou com um endereço compartilhado, uma conexão com o Procy da qual nada chega por 15 segundos é fechada, e o cliente se conecta de novo. Qualquer dado conta, então um link ocupado e lento não é cortado. Os outros dispositivos mantêm o próprio intervalo `keep_alive` do cliente.

## Limites {#limits}

| Limite | Valor |
| --- | --- |
| Conexões abertas por túnel | 100 |
| Novas conexões por túnel | 20 por segundo, até 100 de uma vez |
| Túneis por dispositivo de entrada | 50 |
| Tempo para estabelecer uma conexão | 30 segundos |
| Tempo ocioso | sem limite |

Você pode [alterá-los](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices) no seu próprio servidor, exceto o tempo ocioso.

* **Uma conexão aberta termina quando qualquer um dos dois dispositivos perde a conexão com o Procy**, por exemplo quando um cliente reinicia. No Procy hospedado, conte com isso pelo menos uma vez por dia. O aplicativo precisa se conectar de novo. Com [failover](#failover-several-entry-or-exit-devices), a nova conexão funciona na hora.
* Um túnel tem no máximo 8 dispositivos de entrada e 8 dispositivos de saída.
* Os bytes contam como tráfego de túnel do dispositivo de entrada que recebeu a conexão, uma vez por conexão. Os das conexões [diretas](#how-the-data-goes) não contam.

## API {#api}

Na API, um túnel entre dispositivos é uma *door*. Os administradores os gerenciam. Os usuários com a permissão `tunnels` veem aqueles cujos dispositivos eles podem acessar, todos. Os exemplos usam um [token de API](/docs/api-and-cli/api-authentication/):

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "Warehouse to ERP",
  "entry_client_id": "warehouse-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "erp-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` e `exit_client_id` são os IDs dos dispositivos, não os nomes deles. A resposta tem o `id` do túnel, as linhas `entry_config` e `exit_config` para os dispositivos que precisam delas, as duas impressões digitais e `status` com `status_detail`. Em `devices`, `from_server` diz para cada dispositivo se o Procy configura o túnel nele: `on`, `off` (o `rport.conf` dele não permite) ou `needs_update` (o cliente dele é anterior à 0.46.0).

* `GET /doors` os lista; `filter[client_id]` limita a lista a um dispositivo. `GET /doors/{id}` retorna um.
* `PUT /doors/{id}` substitui o túnel **inteiro**, então envie todos os campos. `"enabled": false` o desativa; sem `enabled`, o túnel é ativado.
* `path` diz [o caminho dos dados](#how-the-data-goes): `relay` (o padrão), `direct_first` ou `direct`. Se ficar de fora de um `PUT`, continua como está. `open_direct` na resposta é quantas das conexões abertas são diretas.
* `DELETE /doors/{id}` o exclui.
* Para [failover](#failover-several-entry-or-exit-devices), envie `entry_client_ids` e `exit_client_ids` com todos os dispositivos, em ordem, em vez de `entry_client_id` e `exit_client_id`. A resposta tem as duas listas e `devices`, o estado e as linhas de cada dispositivo. Um `PUT` sem as listas mantém os outros dispositivos, desde que o primeiro continue.

Em um servidor que tem os túneis entre dispositivos [desativados](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices), essas rotas respondem `404`.
