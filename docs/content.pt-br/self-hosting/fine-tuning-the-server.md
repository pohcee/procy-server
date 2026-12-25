---
title: "Ajuste fino do servidor"
weight: 110
slug: fine-tuning-the-server
source_hash: 60888f6ef91a5fd2b4589ea4af8e5ae5c004f89d62ee0a64155d70fa52eef5b0
---
{{< toc >}}

Configurações de um servidor auto-hospedado: quantos clientes se reconectam ao mesmo tempo após um reinício (`max_concurrent_ssh_handshakes`), quanto de [portas públicas](#public-ports) as suas organizações podem permitir, os [túneis entre dispositivos](#tunnels-between-devices) e o [armazenamento em nuvem](#cloud-storage).

## Reconexão dos clientes {#reconnecting-clients}

Ajuste um servidor com muitos clientes para que todos se reconectem rapidamente após um reinício. A configuração é `max_concurrent_ssh_handshakes` na seção `[server]` do `rportd.conf`.

### O que ela faz {#what-it-does}

Quando o servidor volta depois de ficar fora do ar, todos os clientes tentam se reconectar ao mesmo tempo (o "efeito manada", ou thundering herd). Cada conexão começa com um handshake SSH, que consome tempo de CPU. Se muitos handshakes rodam ao mesmo tempo, todos ficam lentos, atingem o tempo limite e recomeçam.

`max_concurrent_ssh_handshakes` limita quantos handshakes rodam ao mesmo tempo; os outros esperam em uma fila. O padrão é metade do número de núcleos de CPU (no mínimo 1). O `rportd` registra um aviso se você o definir acima do dobro do número de núcleos.

```text
[server]
  ## O padrão é metade do número de núcleos de CPU.
  #max_concurrent_ssh_handshakes = 4
```

### Perguntas {#questions}

#### Posso remover o limite? {#can-i-remove-the-limit}

Não. Sem um limite, o servidor fica sobrecarregado justamente quando mais precisa dos seus recursos: durante reconexões em massa.

#### O que acontece se eu aumentá-lo? {#what-happens-if-i-raise-it}

Mais handshakes rodam ao mesmo tempo. Isso só ajuda se o servidor tiver CPU para concluí-los antes que os clientes atinjam o tempo limite. Em uma máquina com 2 núcleos lentos, 100 handshakes disputam o tempo de CPU, todos atingem o tempo limite e nenhum cliente se conecta. Em uma máquina com 256 núcleos, 100 seria um valor conservador.

#### O que acontece se eu defini-lo baixo demais? {#what-happens-if-i-set-it-too-low}

Os clientes entram na fila e esperam mais, e esperas longas viram tempos limite do lado do cliente. Os clientes tentam de novo com um intervalo crescente (até o seu `max_retry_interval`), então cada tempo limite atrasa a próxima tentativa, e demora mais até todos os clientes voltarem.

#### Como devo ajustá-lo? {#how-should-i-tune-it}

* **Comece com o padrão.** A CPU normalmente é o limite, e metade do número de núcleos tem dado os resultados mais estáveis.
* **Dimensione o servidor** para o pico depois de uma parada: CPU, memória e rede.
* **Meça** o uso de CPU, a largura de banda e quanto tempo leva até todos os clientes voltarem após um reinício, e depois ajuste em pequenos passos.

### Outras recomendações {#further-recommendations}

* **Planeje as paradas.** Mantenha os reinícios curtos e evite os horários de pico.
* **Monitore** a CPU, a largura de banda e a proporção de conexões bem-sucedidas, principalmente logo após um reinício.
* **Teste** tempestades de reconexão em um ambiente de teste antes de alterar o valor em produção.
* **Distribua a carga.** Com [vários nós no Postgres](/docs/self-hosting/postgres/#run-several-nodes) e chamadas entre pares, qualquer número de nós aceita clientes, e a configuração vale para cada um.

## Portas públicas {#public-ports}

Cada organização escolhe se tem portas públicas: **Desativado**, **Com uma lista de IPs** ou **Abertas a todos** (veja [organizações](/docs/hosted/organizations/#public-ports)). Um servidor com uma única organização, no SQLite, tem a mesma configuração na sua página Organização. No `rportd.conf`, você define o máximo que uma organização pode escolher e com o que uma nova organização começa:

```toml
[public_ports]
  ## O máximo que uma organização pode escolher: "open" (padrão), "list" ou "off".
  #max = "open"
  ## Com o que uma nova organização começa: "open" (padrão), "list" ou "off". No máximo max.
  #new_organizations = "open"
```

* **`max`** limita o que uma organização pode escolher. Uma organização recebe o menor entre a sua própria escolha e `max`. A escolha dela é mantida, então aumentar `max` de novo a devolve; até lá, a página Organização informa que o servidor permite menos, e as opções mais altas não podem ser escolhidas. Uma escolha acima de `max` é recusada com `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** é aquilo com que uma organização começa quando é criada: pelo `rportd org add`, pelo cadastro ou pelo console do operador, e a organização `default` de um novo banco de dados SQLite. Por enquanto, é `open`. O `rportd` não inicia com um valor que não conhece, nem com `new_organizations` acima de `max`.
* **Atualizar não muda nada.** Todas as organizações que existiam antes dessa configuração aparecem como Abertas a todos, no SQLite e no Postgres, até que os administradores delas a alterem.
* **Reduzir `max` fecha o que ele não permite mais.** Na inicialização, depois que os seus dispositivos voltam, cada servidor fecha os túneis que a configuração da organização e o `max` não permitem mais, com as suas conexões abertas. Os túneis próprios de um dispositivo (`remotes`) e os túneis que ele recupera ao se reconectar são verificados à medida que abrem.

Em um cluster, defina o mesmo `max` em todos os nós: cada nó verifica os túneis dos dispositivos que mantém. Uma alteração na configuração de uma organização chega a todos os nós em segundos. Enquanto um nó estiver em uma versão mais antiga, restringir a configuração é recusado com `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` ("Try again when the update is finished."); ampliá-la funciona.

Se um nó não conseguir ler a configuração de uma organização, por exemplo enquanto o Postgres está fora do ar, ele não abre nenhuma nova porta pública para ela (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) e não fecha nenhuma que esteja aberta. Os dispositivos continuam se conectando.

## Túneis entre dispositivos {#tunnels-between-devices}

{{< anchor "local-doors" >}}

Os [túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) (beta, a partir da versão 0.33.0) permitem que uma máquina em uma rede alcance um serviço atrás de outro dispositivo. A partir da versão 0.34.0, eles vêm ativados; antes disso, precisavam de `enabled = true`. O `rportd.conf` os chama de doors. Para desativá-los, defina isto e reinicie o `rportd`:

```toml
[doors]
  enabled = false
```

As outras configurações são os limites deles. Estes são os padrões:

```toml
[doors]
  ## Quantas conexões um túnel pode ter abertas ao mesmo tempo
  #max_connections = 100
  ## Quantas novas conexões um túnel aceita por segundo, e em um pico
  #new_per_second = 20
  #burst = 100
  ## Quantos túneis um dispositivo de entrada pode ter
  #max_per_client = 50
  ## O tempo máximo para estabelecer uma conexão
  #setup_timeout = '30s'
```

* Todos precisam ser maiores que 0. Com `enabled = true` no arquivo, o `rportd` não inicia de outra forma. Sem isso, os túneis entre dispositivos ficam desativados, e o log diz por quê.
* Os limites valem para cada túnel, não para o servidor inteiro.
* Estar ativado não abre nada por si só. Um administrador precisa criar cada túnel, e ele também precisa estar no `rport.conf` dos seus dois dispositivos.
* Os túneis entre dispositivos não usam nenhuma porta no servidor.
* Desativados, o servidor recusa as conexões deles e a API `/doors` responde `404`. Os túneis que você criou são mantidos.

Em um cluster, use as mesmas configurações em todos os nós.

## Armazenamento em nuvem {#cloud-storage}

O [armazenamento em nuvem](/docs/remote-access/cloud-storage/) (beta, a partir da versão 0.44.0) vem ativado por padrão.
O conteúdo dos arquivos vai diretamente entre os dispositivos e o Google; o servidor guarda as configurações, envia a
cada dispositivo tokens de curta duração e mostra o que os dispositivos informam. O `rportd.conf` chama a seção de
`[cloud_storage]`, porque `[storage]` é onde o servidor guarda os próprios dados. Para desativá-lo, defina isto e
reinicie o `rportd`:

```toml
[cloud_storage]
  enabled = false
```

As outras configurações, com os padrões:

```toml
[cloud_storage]
  ## When a device is told its token expires, at most, so that it asks for a new one: from 10 minutes to 1 hour
  #token_lifetime = '1h'
  ## How often each device with copies or cloud drives is sent its settings again, with fresh tokens.
  ## Must be shorter than token_lifetime.
  #push_interval = '30m'
  ## How long the last status of a copy or cloud drive that nothing was heard of is kept
  #status_retention = '720h'
```

* **Desativado**, a API `/storage` e `/clients/{id}/storage` responde `404`, os dispositivos não recebem nada e o site
  oculta o armazenamento em nuvem. Locais, cópias e unidades são mantidos. Os dispositivos da 0.44 param todas as
  cópias e unidades na nuvem quando se conectam ao servidor reiniciado, também as que usam o acesso do próprio
  dispositivo ao Google. Nada é excluído: os dispositivos mantêm os índices das cópias e os caches das unidades, e
  recomeçam quando ele é ativado de novo.
* **Acesso de saída.** Para locais de armazenamento com uma chave de conta de serviço, o servidor entra em
  `oauth2.googleapis.com` e limita cada token em `sts.googleapis.com`. **Verificar acesso** também acessa
  `storage.googleapis.com`. Tudo em TCP 443; o servidor usa a variável de ambiente `HTTPS_PROXY` se ela estiver
  definida. Locais com o acesso do próprio dispositivo não precisam de nada disso.
* **O cofre.** As chaves ficam no [cofre](/docs/automation/vault/) da organização. Ele precisa estar desbloqueado para
  adicionar ou substituir uma chave, e para criar tokens.
* **Postgres.** `rportd migrate` adiciona as tabelas do armazenamento em nuvem (migração 2600) e concede ao papel dos
  dispositivos as duas funções pelas quais os processos de dispositivos guardam o que os dispositivos informam.
  Enquanto isso não for concedido, os processos de dispositivos não guardam status, e os dispositivos só recebem as
  configurações dos processos de API. Nós da 0.43 ao lado da 0.44 não precisam de nada, e a 0.43 funciona no banco de
  dados da 0.44 (os dispositivos que se conectam à 0.43 param as cópias e unidades na nuvem, como quando o
  armazenamento em nuvem está desativado). Veja [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Um cluster.** Use as mesmas configurações `[cloud_storage]` em todos os nós. Só os processos de API, que têm o
  cofre, criam tokens; os processos de dispositivos os repassam selados e não conseguem lê-los.

Os dispositivos precisam da versão 0.44.0 ou mais recente do cliente. Clientes mais antigos não recebem nada novo e não
notam nenhuma diferença.
