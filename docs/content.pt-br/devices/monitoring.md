---
title: "Monitoramento de dispositivos: CPU, memória e disco"
weight: 60
slug: monitoring
source_hash: f0c420584a82ad8fbd3af40b15eeafb00ccf8e7eaa17ab7c08b0f4ab8f13ef53
---
{{< toc >}}

O cliente Procy coleta dados básicos de desempenho do dispositivo e os envia ao servidor. Use-os para ver o quanto um
dispositivo está ocupado e o que enche os discos dele. Vale para o Procy hospedado e para servidores auto-hospedados. O monitoramento vem ativado por
padrão.

O cliente coleta:

- uso de CPU (percentual)
- uso de memória (percentual)
- uso de E/S (percentual)
- o nível de ocupação de discos e pontos de montagem
- opcionalmente, a largura de banda de até duas placas de rede

## Onde ver {#where-to-see-it}

Abra um dispositivo e vá até a aba **Monitoramento**. Ela mostra o uso de CPU, memória e disco nas últimas 2 a 48 horas.
Os usuários precisam da [permissão](/docs/hosted/permissions-model/) `monitoring`.

Pela API, `/api/v1/clients/{client_id}/metrics`, `/graph-metrics` e `/mountpoints` retornam os dados. Veja
a [referência da API](/docs/api/).

O Procy não envia alertas. Para alertar com base em limites, busque os dados pela API e alimente o seu próprio sistema de alertas.

## Configurações do cliente {#client-settings}

Para definir isso em muitos dispositivos de uma vez, use um [perfil de dispositivos](/docs/devices/device-profiles/) (cliente
Procy 0.47.0 ou posterior): vale o que um perfil ou a aba **Configurações** do dispositivo define, e o arquivo define o resto.

A seção `[monitoring]` do `rport.conf` controla o que o cliente coleta:

```toml
[monitoring]
  ## Defina como false para parar de enviar dados de monitoramento.
  enabled = true
  ## Com que frequência coletar, em segundos. Valores abaixo de 60 passam a 60.
  #interval = 60
  ## Quais sistemas de arquivos e pontos de montagem acompanhar.
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  #fs_path_exclude = ['/mnt/*','h:']
  ## Largura de banda de duas placas de rede: nome do dispositivo e velocidade máxima em Mbit/s.
  #net_lan = ['eth0', '1000']
  #net_wan = ['', '1000']
```

Desative o monitoramento nos dispositivos em que você não precisa dele, para economizar largura de banda. Se a configuração de um cliente não tem a
seção `[monitoring]`, copie-a do
[rport.example.conf](https://github.com/pohcee/procy-server/blob/main/rport.example.conf), que documenta todas as
opções.

## Configurações do servidor (auto-hospedado) {#server-settings-self-hosted}

A seção `[monitoring]` do `rportd.conf` desativa o monitoramento no servidor inteiro (`enabled = false`) e define por quanto
tempo os dados são guardados:

```toml
[monitoring]
  #enabled = true
  ## Use o sufixo d (dias) ou h (horas).
  #data_storage_duration = "7d"
```

Os dados mais antigos são excluídos automaticamente. Com SQLite, os dados ficam em `monitoring.db` no diretório de dados do servidor; com
[Postgres](/docs/self-hosting/postgres/), ficam no banco de dados. Planeje o espaço: com centenas de dispositivos, os dados podem
chegar a 10 GB ou mais. Para manter o `monitoring.db` em outro disco, substitua-o por um link simbólico.
