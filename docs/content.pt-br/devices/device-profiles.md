---
title: "Perfis de dispositivos"
weight: 32
slug: device-profiles
source_hash: c9f6dad47a2d974da928d6453ba339a8f55ab51b98a6414771249232ccb0120a
---
{{< toc >}}

Um perfil de dispositivos define configurações em muitos dispositivos de uma vez. Você o gerencia no Procy em vez do
`rport.conf` de cada dispositivo, escolhe para quais [grupos de dispositivos](/docs/devices/client-groups/) ele vale, e o
Procy o envia aos dispositivos deles em segundos, sem reiniciar nada. Um dispositivo que entra depois em um grupo recebe o
mesmo. Os perfis definem como os dispositivos são [monitorados](/docs/devices/monitoring/) e quais [túneis entre
dispositivos](/docs/remote-access/tunnels-between-devices/), cópias, [unidades na
nuvem](/docs/remote-access/cloud-storage/) e [backups](/docs/devices/backups/) eles têm.

Os dispositivos precisam do cliente Procy 0.47.0, e você precisa do servidor 0.47.0, se você mesmo o hospeda. Os dispositivos
com clientes mais antigos continuam funcionando com o `rport.conf` deles. Túneis em perfis precisam do servidor 0.48.0, e de
nenhum cliente mais novo. Cópias e unidades na nuvem em perfis precisam do servidor 0.49.0 e do cliente 0.44.0. Backups
em perfis precisam do servidor 0.50.0 e do cliente 0.50.0.

## Criar um perfil {#create-a-profile}

Os administradores encontram os perfis em **Configurações → Perfis de dispositivos**.

1. Clique em **Adicionar perfil** e dê um nome a ele.
2. Escolha os grupos de dispositivos para os quais ele vale. Você também pode adicionar dispositivos avulsos.
3. Marque o que o perfil define. O que você não marcar fica com o próximo perfil e com o `rport.conf` de cada dispositivo.
4. Adicione [túneis](#tunnels), [cópias e unidades na nuvem](#cloud-storage), e [backups](#backups), se os
   dispositivos precisarem deles.
5. Clique em **Criar perfil**. Abra-o na lista para ver como ele está em cada um dos seus
   dispositivos.

Um perfil pode definir:

- **Monitoramento**: ativado ou desativado.
- **Medir a cada**: de 60 a 3600 segundos.
- **Tipos de sistemas de arquivos**: só são medidos as unidades e os pontos de montagem com estes sistemas de arquivos.
- **Unidades e pontos de montagem excluídos**: por exemplo, `/mnt/*` ou `h:`.
- **Placas de rede**: a placa com a rota padrão, seja qual for o nome dela no dispositivo; uma placa LAN e uma WAN pelo nome;
  ou nenhuma.

## Túneis {#tunnels}

Um perfil pode dar a cada um dos seus dispositivos um [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/)
próprio, em vez de você criar um por dispositivo. Clique em **Adicionar túnel** no perfil e escolha a direção:

- **De cada dispositivo**: as máquinas na rede de cada dispositivo se conectam a ele e alcançam um serviço em outro lugar.
  Por exemplo, cada filial alcança o sistema de pedidos da matriz.
- **Para cada dispositivo**: as máquinas em um lugar se conectam a um dispositivo de lá e alcançam um serviço em cada
  dispositivo ou por trás dele. Por exemplo, a matriz alcança a impressora de cada filial.

A outra ponta é a mesma para todos os dispositivos: um dispositivo, ou até 8 para
[failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices). Um dispositivo do perfil que
é ele mesmo a outra ponta não recebe o túnel.

**Endereço** é onde o dispositivo de entrada escuta. De cada dispositivo, você pode escolher **O endereço de rede do
dispositivo**: cada dispositivo escuta então no próprio endereço, na placa de rede com a rota padrão, e o túnel acompanha
quando esse endereço muda. Para isso os dispositivos precisam do cliente Procy 0.47.0; para as outras opções, 0.46.0 basta.
Onde os dispositivos recebem o endereço por DHCP, reserve-o, já que as máquinas que se conectam precisam conhecê-lo.

**Primeira porta** e **Última porta**: para cada dispositivo, todos os túneis começam no mesmo dispositivo de entrada, então
cada um precisa de uma porta própria. O Procy dá a cada dispositivo uma porta livre do intervalo, e o dispositivo a mantém. A
página do perfil mostra qual.

**Origens permitidas** começa com as redes privadas (`10.0.0.0/8`, `172.16.0.0/12` e `192.168.0.0/16`), já que as redes dos
locais são diferentes. Informe origens mais restritas se puder.

**Caminho dos dados**: pelo servidor do Procy, diretamente entre os dois dispositivos quando possível, ou somente diretamente. Vale
para o túnel de cada dispositivo. O caminho direto precisa do cliente Procy 0.52.0 nos dois; veja
[conexões diretas](/docs/devices/direct-connections/).

São túneis comuns: eles ficam na página **Túneis** com o status e a atividade deles, e recebem o nome do túnel do perfil e do
dispositivo, como "Orders (branch-12)". Você os altera só no perfil. Os túneis de vários perfis se somam, e os túneis que você
mesmo criou ficam como estão. Como todo dispositivo com um túnel entre dispositivos, esses dispositivos ficam na lista de
dispositivos enquanto estão offline, não importa por quanto tempo, até você excluí-los. Eles também mantêm os túneis, mesmo
que o grupo do perfil seja um só de dispositivos conectados.

{{< hint type=important >}}
Quando um dispositivo sai do perfil, ou você exclui o túnel ou o perfil, o Procy exclui o túnel do dispositivo e as conexões
dele terminam.
{{< /hint >}}

A página do perfil mostra o túnel de cada dispositivo, ou por que ele não tem nenhum:

- **Sendo configurado**: ele é criado ou alterado em segundos.
- **Aguardando o dispositivo informar o endereço dele**: o cliente dele é antigo demais, ou ele não se conectou desde que
  você o atualizou.
- **Outro túnel usa este endereço e esta porta**: altere um dos dois.
- **Nenhuma porta do intervalo está livre**: aumente o intervalo.
- **O dispositivo de entrada tem o máximo de túneis que este servidor permite**: 50, a menos que o servidor defina outro
  valor ([`max_per_client`](/docs/remote-access/tunnels-between-devices/#limits)). Use outro dispositivo de entrada para
  alguns dos dispositivos.
- **O dispositivo na outra ponta não existe mais**: escolha outro no perfil.

## Armazenamento em nuvem {#cloud-storage}

Um perfil pode dar a cada um dos seus dispositivos [cópias](/docs/remote-access/cloud-storage/#copies) e [unidades na
nuvem](/docs/remote-access/cloud-storage/#cloud-drives), em um local de armazenamento ou no [armazenamento
compartilhado](/docs/remote-access/shared-storage/). Por exemplo, cada filial copia `D:\Exports` para o mesmo bucket, cada uma
para a própria pasta. Clique em **Adicionar cópia** ou **Adicionar unidade na nuvem** no perfil. As configurações são as da cópia
ou unidade de um só dispositivo, exceto estas:

- **Pasta no local**: `{device}` representa a pasta própria de cada dispositivo. Ela precisa ser uma das pastas quando os
  dispositivos gravam ali, para que não sobrescrevam os arquivos uns dos outros: `{device}/Exports/` vira
  `branch-12/Exports/` no dispositivo "branch-12". Sem ela, todos os dispositivos usam a mesma pasta, o que só uma cópia de
  download e uma unidade somente leitura podem fazer.
- **Pasta em cada dispositivo**: uma pasta do Windows como `D:\Exports`, ou uma como `/srv/exports` para os demais
  dispositivos. Para um grupo com os dois, adicione uma cópia para cada tipo. Unidades compartilhadas salvas não podem ser
  usadas, porque pertencem a um só dispositivo.
- **Primeira letra de unidade livre**: cada dispositivo Windows recebe a primeira letra a partir de Z:, em ordem decrescente,
  que nenhuma outra das suas unidades na nuvem usa. O Procy não vê quais outras letras estão em uso ali. Escolha uma letra se
  ela precisar ser a mesma em todos os dispositivos.

A pasta de um dispositivo recebe o nome do dispositivo quando a cópia ou unidade dele é criada, ou o nome com um número se outra
cópia ou unidade já usa essa pasta. Ela continua a mesma se você renomear o dispositivo depois.

Uma pasta em que um dispositivo gravou continua sendo desse dispositivo, mesmo se você o remover do perfil ou o excluir. Outro
dispositivo com o mesmo nome recebe uma pasta com um número, então os arquivos dele nunca se misturam com os do primeiro.

São cópias e unidades na nuvem comuns: cada uma fica na aba **Arquivos → Armazenamento em nuvem** do dispositivo dela, onde você também pode
executar ou pausar uma cópia. Você só as altera e exclui no perfil. As de vários perfis se somam, e as que você mesmo criou
ficam como estão.

{{< hint type=important >}}
Quando um dispositivo sai do perfil, ou você exclui a cópia, a unidade ou o perfil, a cópia para, e a unidade é removida depois
que os arquivos em espera são enviados. Todos os outros arquivos ficam, no dispositivo e no bucket.
{{< /hint >}}

A página do perfil mostra como está a cópia ou unidade de cada dispositivo, ou por que ele não tem nenhuma:

- **Outra cópia ou unidade na nuvem usa esta pasta do local de armazenamento**: veja [uma pasta, um
  gravador](/docs/remote-access/cloud-storage/#one-folder-one-writer). Escolha outra pasta no perfil.
- **Outra unidade na nuvem do dispositivo tem esta letra de unidade ou pasta**: altere uma das duas.
- **Esta pasta é para outro sistema operacional**, ou **este não é um dispositivo Windows**: não há nada a fazer se o grupo tem
  os dois tipos de dispositivos.
- **O local de armazenamento não existe mais, ou o armazenamento compartilhado está desativado**: escolha outro no perfil.
- **O cliente Procy deste dispositivo não aceita armazenamento em nuvem**: atualize-o, ou remova `enabled = false` em
  [`[storage]`](/docs/devices/cloud-storage/) no `rport.conf` dele.

## Backups {#backups}

Um perfil pode dar a cada um dos seus dispositivos um [backup](/docs/devices/backups/). Por exemplo, cada filial copia o
backup mais recente de `D:\Backups` para o mesmo bucket, cada uma para a própria pasta. Clique em **Adicionar backup** no
perfil. As configurações são as do backup de um só dispositivo, exceto estas:

- **Pasta no local**: `{device}` representa a pasta própria de cada dispositivo e precisa ser uma das pastas, como
  `{device}/Nightly/`.
- **Pasta em cada dispositivo**: uma pasta do Windows como `D:\Backups`, ou uma como `/srv/backups` para os demais
  dispositivos.

O perfil não diz quando os backups são executados. Depois de salvar o perfil, adicione para ele um agendamento do tipo
**Backup** na página **Agendamentos**: escolha o backup do perfil em **O que executar**. Ele é executado em todos os
dispositivos do perfil.

Cada dispositivo com o cliente Procy 0.50.0 ou mais recente recebe um backup. São backups comuns: cada um fica na página
**Backups** e na aba **Arquivos → Armazenamento em nuvem** do seu dispositivo, onde você também pode executá-lo e pausá-lo. Você só
os altera e exclui no perfil.

{{< hint type=important >}}
Quando um dispositivo sai do perfil, ou você exclui o backup ou o perfil, o Procy exclui a configuração de backup do
dispositivo. Os backups copiados até então ficam no bucket.
{{< /hint >}}

## Qual configuração vale {#which-setting-counts}

Um dispositivo pode ter vários perfis. Para cada configuração, vale o primeiro destes que a define:

1. as configurações próprias do dispositivo
2. os perfis, na ordem da lista; mova-os para cima e para baixo com as setas
3. o `rport.conf` do dispositivo

Assim, um perfil para todos os dispositivos pode definir o intervalo, e outro acima dele pode definir um mais curto para alguns
deles.

Quando você exclui um perfil, ou um dispositivo sai do grupo, volta a valer o próximo nesta ordem.

## Configurações de um só dispositivo {#settings-of-one-device}

A aba **Configurações** de um dispositivo mostra cada configuração, o valor dela e de onde ele vem. Os administradores a
alteram só para este dispositivo com **Alterar para este dispositivo**. Em **Placas de rede → Estas placas**, eles
veem as placas que o dispositivo informou.

O dispositivo pode estar em um destes estados:

- **Aplicado**: o dispositivo está usando as configurações.
- **Sendo enviado**: as configurações estão a caminho.
- **Aguardando o dispositivo**: o dispositivo está offline e as recebe quando se conectar.
- **Problema**: o dispositivo não consegue usar uma delas, por exemplo porque não tem uma placa de rede com esse
  nome, ou não aceitou as configurações. Para a que ele não consegue usar vale o `rport.conf` dele; as outras são usadas.
- **Precisa de atualização**: o cliente dele é anterior à versão 0.47.0.
- **Recusado pelo dispositivo**: o `rport.conf` dele recusa configurações do servidor.

## Recusar configurações do servidor {#refuse-settings-from-the-server}

Para que só o arquivo de um dispositivo decida, adicione isto ao `rport.conf` dele e reinicie o cliente:

```toml
[client]
  settings_from_server = false
```

## Pela API {#through-the-api}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/device-profiles \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Branch offices",
    "client_group_ids": ["branches"],
    "settings": {
      "monitoring": {
        "interval_s": 300,
        "fs_path_exclude": ["/mnt/*"],
        "network": {"mode": "auto"}
      }
    },
    "tunnels": [{
      "name": "Orders",
      "direction": "from_device",
      "client_ids": ["head-office"],
      "listen_host": "lan",
      "port": 8080,
      "sources": ["192.168.0.0/16"],
      "target": "127.0.0.1:80",
      "path": "direct_first"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` substitui um perfil (envie de volta o `id` de cada túnel, cópia, unidade na nuvem e
backup, ou os dispositivos recebem novos), `PUT /api/v1/device-profiles-order` altera a ordem, e
`/api/v1/clients/{client_id}/settings` tem as configurações de um dispositivo. Veja a [referência da API](/docs/api/). As
alterações ficam no log de auditoria.
