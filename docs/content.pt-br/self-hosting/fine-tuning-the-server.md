---
title: "Ajuste fino do servidor"
weight: 110
slug: fine-tuning-the-server
source_hash: 206e4e39099d0489a783f5d95ddea898e4f5030d3c42a496ef00332037e96784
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
* Estar ativado não abre nada por si só. Um administrador precisa criar cada túnel.
* Os túneis entre dispositivos não usam nenhuma porta no servidor.
* Desativados, o servidor recusa as conexões deles e a API `/doors` responde `404`. Os túneis que você criou são mantidos.

Em um cluster, use as mesmas configurações em todos os nós.

## Conexões diretas {#direct-connections}

Para as [conexões diretas](/docs/devices/direct-connections/) (a partir da versão 0.52.0), informe servidores STUN em `[direct]`; este
servidor pode ser um deles. Veja [no seu próprio servidor](/docs/devices/direct-connections/#on-your-own-server).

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
  ## The longest a device may use a token before it must ask for a new one: from 10 minutes to 1 hour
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
  `storage.googleapis.com`. Para os tokens das pessoas no [armazenamento
  compartilhado](/docs/remote-access/shared-storage/), ele também acessa `iamcredentials.googleapis.com`. Tudo em TCP
  443; o servidor usa a variável de ambiente `HTTPS_PROXY` se ela estiver definida. Locais com o acesso do próprio
  dispositivo não precisam de nada disso.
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

### Armazenamento do Procy {#procy-storage}

O [armazenamento compartilhado](/docs/remote-access/shared-storage/) fica no próprio bucket de uma organização, que não
precisa de nada além disso, ou no **armazenamento do Procy**: um bucket que você, o operador do servidor, mantém para
organizações sem conta própria do Google Cloud. Cada organização recebe uma pasta nele, com um limite de tamanho. Os
arquivos vão diretamente entre os dispositivos ou os computadores das pessoas e o Google, com tokens de curta duração
que o servidor limita à pasta da organização (e, para as pessoas, às pastas que as regras delas dão). Servidor 0.45.0 ou
mais recente; sem `procy_bucket`, o armazenamento do Procy não é oferecido.

```toml
[cloud_storage]
  ## O bucket do armazenamento do Procy. Padrão: '' (não oferecido)
  #procy_bucket = 'example-procy-storage'
  ## A pasta das pastas das organizações: cada uma recebe <procy_prefix><id da organização>/. Padrão: 'orgs/'
  #procy_prefix = 'orgs/'
  ## O limite de tamanho de uma organização, a menos que um operador defina outro (GB = 10^9 bytes, GiB = 2^30).
  ## Padrão: '10GB'
  #procy_default_limit = '10GB'
  ## O bucket em que o Google grava os logs de uso do procy_bucket, para os downloads e requisições de cada organização.
  ## Padrão: '' (só os bytes armazenados são contados)
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## Um arquivo de credenciais do Google de uma conta que pode gerenciar o procy_bucket. Padrão: '' (as credenciais
  ## padrão de aplicativo: no Google Cloud, a conta de serviço da máquina)
  #procy_credentials = ''
  ## A conta de serviço a partir da qual os tokens das pessoas são criados, para que um token copiado de um computador
  ## pare de funcionar depois de 15 minutos. Padrão: '' (os tokens das pessoas são criados a partir do próprio token
  ## do servidor e funcionam até uma hora)
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

Configure os buckets uma vez, com o comando [`gcloud`](https://cloud.google.com/sdk/docs/install). Os exemplos usam o
projeto `example-project` e os buckets acima:

```shell
# O bucket: privado, com arquivos excluídos e sobrescritos guardados por 7 dias (os administradores os restauram no site)
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# Os logs de uso: o Google os grava a cada hora; exclua-os após 30 dias (o servidor lembra o que leu por 40)
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# A conta do servidor (aqui a conta de serviço dos nós) gerencia os arquivos e lê os logs
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

Desative o controle de versões de objetos: a exclusão reversível já guarda o que foi sobrescrito. Não adicione nenhuma
regra de ciclo de vida que exclua arquivos no bucket: o próprio servidor exclui a pasta de uma organização quando chega
a hora. Uma regra que cancela envios em várias partes incompletos depois de alguns dias não tem problema.

Os tokens das pessoas são criados a partir de um token de 15 minutos da `procy_token_account` e depois limitados às
pastas delas. Assim, um token copiado de um computador para de funcionar depois de 15 minutos. A conta precisa de
`roles/storage.objectAdmin` no bucket, e a conta do servidor (a de `procy_credentials`) precisa do papel Criador de
token de conta de serviço nela. Pode ser a própria conta do servidor; então ela precisa do papel nela mesma. A API IAM
Service Account Credentials precisa estar ativada no projeto da conta:

```shell
# A conta a partir da qual os tokens das pessoas são criados (procy_token_account)
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Sem `procy_token_account`, os tokens das pessoas são criados a partir do próprio token do servidor, e funcionam até uma
hora depois de criados; o servidor avisa isso ao iniciar. Se o servidor não puder criar tokens da conta, as pessoas não
conseguem abrir o armazenamento compartilhado no armazenamento do Procy, e o servidor registra o motivo.

As organizações nunca veem a sua conta nem a mensagem do Google. Uma falha do armazenamento do Procy (criar tokens,
listar ou restaurar arquivos excluídos) responde a elas 503 `shared_storage_unavailable` em termos gerais, e um
problema de um dispositivo com ele também é informado em termos gerais; a causa fica só no log do servidor.

* **Quem o recebe.** Em um servidor com [operadores da plataforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features),
  um operador ativa o armazenamento do Procy para cada organização e pode definir o limite dela; as organizações podem
  solicitá-lo. Em um servidor sem operadores, todas as organizações podem escolhê-lo.
* **O limite é flexível.** O servidor conta a pasta de cada organização a cada hora. Nesse meio-tempo, o que o
  `procy` e as cópias e unidades na nuvem dos dispositivos informam ter gravado conta para o limite na hora, então ele
  para de fornecer acesso de gravação em minutos depois que uma organização passa do limite, e com certeza em até uma
  hora. Onde os dispositivos se conectam a um [processo de dispositivos](/docs/self-hosting/postgres/#node-roles)
  separado, o que eles enviam só conta na contagem horária. Os administradores recebem um e-mail em 80% e em 100%. Só
  os arquivos ativos contam: os arquivos em exclusão reversível são cobrados de você pelo Google, mas não contam para o
  limite.
* **Uso.** A contagem horária, e os downloads e requisições lidos dos logs de uso, são as métricas
  `shared_storage_bytes`, `shared_storage_download_bytes` e `shared_storage_requests` da [medição de
  uso](/docs/self-hosting/payment-provider/), nas páginas de uso e nas estimativas de custo. Sem
  `procy_usage_logs_bucket`, só os bytes armazenados são contados.
* **Exclusão.** A pasta de uma organização é excluída 30 dias depois que a organização é excluída, desativa o
  armazenamento do Procy, move o armazenamento compartilhado para fora dele, ou um operador desativa o armazenamento do
  Procy para ela; escolhê-lo de novo antes disso cancela a exclusão. Uma pasta vazia também é programada, já que
  tokens entregues antes ainda podem gravar nela. Uma pasta nunca é excluída enquanto a organização usa o
  armazenamento do Procy: a sua chave está ativada para ela, e o armazenamento compartilhado dela está ativado no
  armazenamento do Procy. A tarefa horária segue isso: programa a exclusão de uma pasta que tem arquivos e que ninguém
  usa, e cancela a de uma pasta em uso. Assim, uma alteração de uma organização que sai do armazenamento do Procy dá
  certo mesmo quando a exclusão não pode ser programada naquele momento; a tarefa horária compensa depois. Cada passo
  fica no log de auditoria.
* **Tarefas.** A contagem, a leitura dos logs e a exclusão rodam em um nó do cluster de cada vez.
* **Acesso de saída.** O servidor cria tokens com `sts.googleapis.com` e `iamcredentials.googleapis.com`, entra em
  `oauth2.googleapis.com` (ou no servidor de metadados no Google Cloud, onde a VM precisa do escopo de acesso
  `cloud-platform`; o IAM ainda o limita) e lista, restaura e exclui em `storage.googleapis.com`, na porta TCP 443. Os
  computadores das pessoas e os dispositivos acessam `storage.googleapis.com` por conta própria.
* **Custos.** O Google cobra de você o que fica armazenado (também os arquivos em exclusão reversível, por 7 dias), as
  requisições e os dados baixados para a internet. Veja os [preços do Google](https://cloud.google.com/storage/pricing).
* **Privacidade.** Você pode ler os arquivos no armazenamento do Procy, e o Procy não os criptografa. Informe as suas
  organizações, como o procy.sh faz na [política de privacidade](https://procy.sh/privacy) dele.

### Locais sem chave {#locations-without-a-key}

As organizações podem dar a um local de armazenamento acesso com **A conta Google do Procy** em vez de uma chave própria
(veja [backups](/docs/devices/backups/#access-without-a-key)). Essa conta é uma conta de serviço sua, do operador.
Servidor 0.50.0 e mais recentes; sem `customer_account`, a opção não é oferecida, e os locais desse tipo que já existem
não recebem tokens.

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

Configure uma vez:

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **Não dê à conta nenhum papel próprio.** As organizações dão a ela papéis nos próprios buckets: Storage Object Admin,
  e Storage Legacy Bucket Reader para ler os rótulos do bucket. Nunca dê a ela acesso a um bucket seu. O servidor recusa
  `procy_bucket`, `procy_usage_logs_bucket` e o bucket das gravações de área de trabalho de qualquer forma.
* **O rótulo.** Antes de adicionar um local desse tipo, e antes de cada novo token, o servidor lê com a conta o rótulo
  `procy-organization` do bucket. Ele só usa o bucket quando o rótulo é o id da organização. Assim, uma organização não
  pode indicar o bucket de outra, mesmo que a conta seja a mesma para todas.
* **Tokens.** O servidor cria os tokens da conta com `procy_credentials` (ou com as credenciais padrão de aplicativo) e
  os limita ao bucket e à pasta do local, como com uma chave. Os dispositivos veem um local desse tipo como um local com
  chave: os clientes não precisam de nada novo para ele.
* **Acesso de saída.** `iamcredentials.googleapis.com`, `sts.googleapis.com` e `storage.googleapis.com`,
  na porta TCP 443.
* **Um cluster.** Defina o mesmo `customer_account` em todos os nós.

Os [backups](/docs/devices/backups/) também enviam e-mail aos administradores da organização quando os backups param de
chegar. Os e-mails passam por [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).
