---
title: "Status das atualizações do sistema operacional"
weight: 50
slug: supervising-update-status
source_hash: 1c6893d024d044c38ff6c43f1122d5223e435e69616da4e93b844987d1513e82
---
{{< toc >}}

O cliente Procy verifica regularmente quais atualizações do sistema operacional estão pendentes no dispositivo e envia um resumo
ao servidor. Você vê o nível de patches de todos os seus dispositivos em um só lugar, sem entrar em cada um deles. Esta página
vale para o Procy hospedado e para servidores auto-hospedados.

Esta página trata das atualizações do sistema operacional. Para ver o resultado da última atualização do próprio cliente Procy, execute
`procy service update --status` no dispositivo (veja [Atualizar clientes](/docs/devices/client-pairing/#updating-clients)).

## Onde ver {#where-to-see-it}

Abra um dispositivo e vá até a aba **Inventário**. O cartão **Status das atualizações** mostra o número de atualizações pendentes e
de atualizações de segurança, se há uma reinicialização pendente e quando o cliente verificou pela última vez. Ele também lista cada atualização pendente.

Pela API, cada dispositivo tem um objeto `updates_status`:

```json
{
  "updates_status": {
    "refreshed": "2026-11-16T06:45:56Z",
    "updates_available": 109,
    "security_updates_available": 41,
    "update_summaries": [
      {
        "title": "libatomic1",
        "description": "libatomic1 10.3.0-1ubuntu1~20.04 Ubuntu:20.04/focal-updates, Ubuntu:20.04/focal-security [amd64]",
        "reboot_required": false,
        "is_security_update": true
      }
    ],
    "reboot_pending": false
  }
}
```

Clique em **Atualizar** ao lado do status para que um dispositivo conectado verifique de novo agora; pela API,
`POST /api/v1/clients/{client_id}/updates-status` faz o mesmo.

Para instalar as atualizações, execute o item integrado **OS updates** da **Biblioteca de scripts** em um dispositivo ou em um grupo
de clientes. Ele instala todas as atualizações pendentes e reinicia o dispositivo se necessário.
Quando termina, o dispositivo informa o status de novo. Um dispositivo que ainda mostra **Reinicialização pendente** (por exemplo,
um host que executa o servidor Procy, que o OS updates nunca reinicia) pode ser reiniciado com o item integrado **Restart**;
a página Dispositivos pode filtrar por **Reinicialização pendente** e reiniciar os dispositivos selecionados.

## Sistemas suportados {#supported-systems}

- Debian e Ubuntu, com `apt-get`
- Red Hat, CentOS e derivados, com `yum` ou `dnf`
- SUSE, com `zypper`
- Windows, com o Windows Update

## Com que frequência ele verifica {#how-often-it-checks}

Por padrão, o cliente verifica a cada 4 horas. Altere isso com `updates_interval` na seção `[client]` do
`rport.conf`, com a unidade `h` (horas) ou `m` (minutos):

```toml
[client]
  updates_interval = '4h'
```

`updates_interval = '0'` desativa o recurso. Nesse caso, uma atualização pedida pelo servidor também é recusada.

## Regras de sudo (Linux) {#sudo-rules-linux}

No Debian, no Ubuntu e no SUSE, só o root pode atualizar as listas de pacotes, e o cliente roda como o usuário sem privilégios `rport`.
O [instalador](/docs/devices/install-and-run-a-client/) cria a regra de sudo necessária. Se você instalou o
cliente manualmente, crie `/etc/sudoers.d/rport-update-status` você mesmo.

Debian e Ubuntu:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true
```

SUSE:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *
```
