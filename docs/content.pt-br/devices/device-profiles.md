---
title: "Perfis de dispositivos"
weight: 32
slug: device-profiles
source_hash: 1e6755d36260fbec3154137abda4b8d997141074ff3d8d0a3e472878f437a7a1
---
{{< toc >}}

Um perfil de dispositivos define configurações em muitos dispositivos de uma vez. Você o gerencia no Procy em vez do
`rport.conf` de cada dispositivo, escolhe para quais [grupos de dispositivos](/docs/devices/client-groups/) ele vale, e o
Procy o envia aos dispositivos deles em segundos, sem reiniciar nada. Um dispositivo que entra depois em um grupo recebe as
mesmas configurações. Por enquanto, os perfis definem como os dispositivos são
[monitorados](/docs/devices/monitoring/).

Os dispositivos precisam do cliente Procy 0.47.0, e você precisa do servidor 0.47.0, se você mesmo o hospeda. Os dispositivos
com clientes mais antigos continuam funcionando com o `rport.conf` deles.

## Criar um perfil {#create-a-profile}

Os administradores encontram os perfis em **Configurações → Perfis de dispositivos**.

1. Clique em **Adicionar perfil** e dê um nome a ele.
2. Escolha os grupos de dispositivos para os quais ele vale. Você também pode adicionar dispositivos avulsos.
3. Marque o que o perfil define. O que você não marcar fica com o próximo perfil e com o `rport.conf` de cada dispositivo.
4. Clique em **Criar perfil**. Abra-o na lista para ver como ele está em cada um dos seus
   dispositivos.

Um perfil pode definir:

- **Monitoramento**: ativado ou desativado.
- **Medir a cada**: de 60 a 3600 segundos.
- **Tipos de sistemas de arquivos**: só são medidos as unidades e os pontos de montagem com estes sistemas de arquivos.
- **Unidades e pontos de montagem excluídos**: por exemplo, `/mnt/*` ou `h:`.
- **Placas de rede**: a placa com a rota padrão, seja qual for o nome dela no dispositivo; uma placa LAN e uma WAN pelo nome;
  ou nenhuma.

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
    }
  }'
```

`PUT /api/v1/device-profiles/{id}` substitui um perfil, `PUT /api/v1/device-profiles-order` altera a ordem, e
`/api/v1/clients/{client_id}/settings` tem as configurações de um dispositivo. Veja a [referência da API](/docs/api/). As
alterações ficam no log de auditoria.
