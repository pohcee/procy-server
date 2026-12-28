---
title: "Perfis de dispositivos"
weight: 32
slug: device-profiles
source_hash: 4aaf80e8fde85fc1c35e66096e4c592e4da6fea1cbd5636c226cb4499317949f
---
{{< toc >}}

Um perfil de dispositivos define configurações em muitos dispositivos de uma vez. Você o gerencia no Procy em vez do
`rport.conf` de cada dispositivo, escolhe para quais [grupos de dispositivos](/docs/devices/client-groups/) ele vale, e o
Procy o envia aos dispositivos deles em segundos, sem reiniciar nada. Um dispositivo que entra depois em um grupo recebe o
mesmo. Os perfis definem como os dispositivos são [monitorados](/docs/devices/monitoring/) e quais [túneis entre
dispositivos](/docs/remote-access/tunnels-between-devices/) eles têm.

Os dispositivos precisam do cliente Procy 0.47.0, e você precisa do servidor 0.47.0, se você mesmo o hospeda. Os dispositivos
com clientes mais antigos continuam funcionando com o `rport.conf` deles. Túneis em perfis precisam do servidor 0.48.0, e de
nenhum cliente mais novo.

## Criar um perfil {#create-a-profile}

Os administradores encontram os perfis em **Configurações → Perfis de dispositivos**.

1. Clique em **Adicionar perfil** e dê um nome a ele.
2. Escolha os grupos de dispositivos para os quais ele vale. Você também pode adicionar dispositivos avulsos.
3. Marque o que o perfil define. O que você não marcar fica com o próximo perfil e com o `rport.conf` de cada dispositivo.
4. Adicione [túneis](#tunnels) se os dispositivos precisarem deles.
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
      "target": "127.0.0.1:80"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` substitui um perfil (envie de volta o `id` de cada túnel, ou os dispositivos recebem
túneis novos), `PUT /api/v1/device-profiles-order` altera a ordem, e
`/api/v1/clients/{client_id}/settings` tem as configurações de um dispositivo. Veja a [referência da API](/docs/api/). As
alterações ficam no log de auditoria.
