---
title: "Gravar sessões de terminal e de área de trabalho remota"
weight: 7
slug: session-recording
source_hash: 0324b151d3d0a12799e6aecde7b8ff4dd20d3be88b44da4dc77071c90bfeef4f
---
{{< toc >}}

Uma organização pode gravar os [terminais no navegador](/docs/remote-access/terminal/) e as [áreas de trabalho remotas no navegador](/docs/remote-access/remote-desktop/) que as suas pessoas abrem, e reproduzi-los depois: o que foi mostrado na tela, na velocidade em que foi mostrado. Cada um fica desativado até que um administrador o ative, e cada um tem a sua própria configuração. Vale para o Procy hospedado e para servidores auto-hospedados. As áreas de trabalho remotas são gravadas a partir do servidor 0.38.0 (ainda não lançado); veja [áreas de trabalho remotas](#remote-desktops) abaixo.

Uma gravação mostra a tela, não os comandos. Ela é uma evidência do que um terminal ou uma área de trabalho mostrou, não de tudo o que foi feito em um dispositivo.

## O que é gravado e o que não é {#what-is-recorded-and-what-is-not}

| Sessão | Gravada |
| --- | --- |
| Terminal no navegador | Sim, quando a organização ativa a gravação |
| Terminal no navegador com a aprovação de um [terminal gravado](/docs/remote-access/access-requests/#recorded-terminal-only) | Sempre, mesmo com a gravação **Desativado**: sem gravação, sem sessão |
| Comandos e scripts executados em dispositivos, a biblioteca, agendamentos | Não |
| O painel de arquivos do terminal (envios, downloads) | Não: o log de auditoria lista cada arquivo |
| [Unidades](/docs/remote-access/drives/) | Não |
| [Área de trabalho remota no navegador](/docs/remote-access/remote-desktop/) (RDP) | Imagens da tela, quando a organização ativa a gravação de áreas de trabalho. Nunca teclas, área de transferência, som ou arquivos |
| Área de trabalho remota no navegador com a aprovação de uma [área de trabalho remota gravada](/docs/remote-access/access-requests/#recorded-remote-desktop-only) | Sempre, mesmo com a gravação de áreas de trabalho **Desativado**: sem gravação, sem sessão |
| VNC, o [proxy RDP](/docs/remote-access/rdp-proxy/), um programa RDP por um túnel | Não |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy rdp`, `procy ssh`, `ssh` por um túnel | Não, e não podem ser |
| [Túneis entre dispositivos](/docs/remote-access/tunnels-between-devices/) | Não, e não podem ser |
| O script que adiciona a sua chave SSH a um dispositivo | Não |

Isso vale também quando a gravação é **Obrigatório**: Obrigatório se aplica somente aos terminais no navegador e, para áreas de trabalho, às áreas de trabalho remotas no navegador. As outras formas de acesso acima continuam abertas para quem tem a permissão para elas; a gravação não as fecha.

O servidor Procy executa a conexão SSH de um terminal no navegador, então ele vê o que o terminal mostra e o grava ali mesmo. A pessoa no terminal não consegue desligar a gravação.

As conexões por `procy connect`, `ssh` e túneis são criptografadas de ponta a ponta: os servidores Procy repassam esse tráfego criptografado e não veem o conteúdo, então não conseguem gravá-lo.

**A gravação é da tela: a saída e os tamanhos do terminal.** As teclas digitadas não são gravadas como tais, mas tudo o que aparece na tela é, inclusive o que você digita quando o shell o repete. Uma senha digitada em um prompt que não repete o texto não aparece na tela, então não é gravada. Por outro lado, uma pessoa pode manter coisas fora da tela: desativar o eco, enviar a saída para outro lugar ou executar comandos cuja saída ela esconde. Portanto, uma gravação contém tudo o que foi mostrado, inclusive segredos: trate as gravações como sensíveis. E ela não prova que nada mais foi feito.

## Ativar {#turning-it-on}

Em **Configurações → Organização → Gravações** (administradores), para terminais:

* **Desativado**: nada é gravado. É o padrão.
* **Gravar quando possível**: os terminais são gravados. Se uma gravação não puder iniciar ou falhar, a sessão continua sem gravação, e a pessoa é avisada.
* **Obrigatório**: sem gravação, sem sessão. Um terminal que não pode ser gravado não inicia, e um cuja gravação falha ou atinge o limite de tamanho termina, com "A sessão terminou porque não pôde ser gravada".
* **Manter gravações por**: do mínimo do servidor (1 dia, a menos que o servidor defina outro) até o máximo dele (padrão 90 dias). As gravações são excluídas esse tempo depois de terminarem.

Desativar a gravação, ou encurtar o tempo pelo qual as gravações são mantidas, pede uma confirmação e é registrado como tal no log de auditoria. Uma retenção encurtada não exclui nada durante 7 dias: até lá, as gravações são mantidas pelo mesmo tempo de antes, para que um engano, ou uma alteração feita para se livrar de uma gravação, possa ser percebido e desfeito.

As pessoas veem isso antes e durante uma sessão: o terminal diz "Esta sessão será gravada" enquanto se conecta, e a barra dele mostra **Gravada** durante todo o tempo em que a gravação estiver em andamento. Em um servidor que não grava, ou que não consegue gravar agora, o terminal não diz que a sessão será gravada.

Cada alteração da configuração fica no log de auditoria, assim como um modo que o servidor restaura a partir da sua cópia (veja abaixo), registrado por `_system`, desde que o log de auditoria do servidor esteja ativado (em um servidor auto-hospedado, `enable_audit_log` em `[api]`).

Quando uma organização passa para **Obrigatório**, os terminais que já estão abertos continuam sem gravação. As configurações mostram quantos estão abertos, e um administrador pode encerrá-los. Em um cluster, a contagem cobre o nó que responde; encerrá-los os encerra em todos os nós em cerca de 10 segundos, ou em até um minuto quando a gravação acabou de se tornar obrigatória.

## Áreas de trabalho remotas {#remote-desktops}

O servidor Procy executa a conexão de uma área de trabalho remota no navegador (por meio do guacd), então ele vê as imagens que a área de trabalho envia ao navegador e as grava ali mesmo. Ele acompanha o desenho em uma tela própria e guarda uma imagem do que mudou, no máximo uma vez por segundo por padrão.

* **Desativado**: o padrão. **Gravar quando possível** e **Obrigatório** funcionam como para os terminais, com uma configuração própria: as áreas de trabalho podem ser obrigatórias enquanto os terminais estão desativados, ou o contrário. As gravações dos dois são mantidas pelo mesmo tempo.
* A pessoa é avisada antes que qualquer coisa da área de trabalho seja mostrada ("Esta área de trabalho remota é gravada."), e a barra da área de trabalho mostra **Gravada** enquanto a gravação estiver em andamento.
* **Obrigatório**: uma área de trabalho que não pode ser gravada não abre. Uma cuja gravação falha, ou atinge o limite de tamanho, termina na hora, e nada mais dela é mostrado. O que ela mostrou logo antes, ainda não armazenado, pode estar faltando: normalmente alguns segundos, e mais de meio minuto se o armazenamento estiver lento.
* **Quando a gravação não consegue acompanhar** a área de trabalho (o armazenamento está lento, ou a área de trabalho desenha mais do que o servidor consegue acompanhar): uma área de trabalho que precisa ser gravada é desacelerada até o ritmo que a gravação consegue acompanhar, e só termina como acima quando a gravação não avança por 5 segundos. Uma outra nunca espera: a gravação dela termina, a pessoa é avisada de que o restante não está sendo gravado, e a gravação é mantida como **failed**, com o motivo de término `recording_behind`. Um armazenamento que não aceita uma parte em até 30 segundos encerra a gravação da mesma forma. Os dois casos ficam no log de auditoria (uma entrada `failed` da gravação).
* **Memória:** um servidor só grava ao mesmo tempo tantas áreas de trabalho quanto `desktop_memory_mb` permite (abaixo). Uma área de trabalho que não cabe não é gravada, ou não abre se precisar ser gravada; a pessoa é orientada a tentar de novo mais tarde.
* Uma área de trabalho cuja conexão cai e volta, mesmo em outra aba, continua na mesma gravação.
* Quando uma organização passa as áreas de trabalho para **Obrigatório**, as que já estão abertas continuam sem gravação. As configurações as listam junto com os terminais, e **Encerrá-las** encerra ambos, em todos os nós, como para os terminais.

**O que é gravado:** imagens da tela e a posição do ponteiro. **O que não é:** as teclas digitadas, a área de transferência (nos dois sentidos), o som, arquivos e unidades, a impressão. O que foi digitado só aparece quando a área de trabalho o mostra, como em um terminal.

**O que pode faltar:** algo que aparece por menos de um segundo (ou por menos do que o tempo entre duas imagens) pode não estar na gravação. As imagens são armazenadas em partes, a cada 10 segundos. Um servidor que para sem fechar uma gravação, como em uma falha, perde o que ainda não tinha armazenado: com um armazenamento que responde na hora, no máximo os últimos 10 segundos e o que ainda estava sendo desenhado: no máximo 8 segundos e, para uma área de trabalho que precisa ser gravada, que é desacelerada no lugar, mais ou menos o que o servidor desenha em um segundo e meio (cerca de 2 segundos medidos sob carga pesada). Com um armazenamento lento, as partes esperam pela anterior, e pode-se perder até cerca de um minuto e meio.

Ativar a gravação de áreas de trabalho requer um servidor capaz de gravá-las: áreas de trabalho remotas ativadas, gravação não desativada, um [armazenamento para gravações de áreas de trabalho](#where-desktop-recordings-are-kept) que passou na verificação e, em um cluster, todos os nós na versão 0.38 ou mais recente compartilhando esse armazenamento. Até lá, a configuração informa por que não pode ser ativada. Alterá-la fica no log de auditoria, como a configuração dos terminais.

**Ativado pelos operadores do Procy.** As gravações de áreas de trabalho ficam no armazenamento dos operadores, por isso,
no procy.sh e em outros servidores com [operadores da plataforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features),
os operadores as ativam para cada organização. Até que o façam, a configuração das áreas de trabalho continua
**Desativado** e mostra **Ativado pelos operadores do Procy** com **Solicitar**: um administrador envia uma solicitação,
com uma mensagem opcional, e os administradores recebem a resposta dos operadores por e-mail. Organizações que já
gravavam áreas de trabalho antes disso (servidor 0.45.0) as mantêm ativadas. As gravações de terminais não precisam dos
operadores. Se os operadores desativarem as gravações de áreas de trabalho, as áreas de trabalho gravadas agora continuam
gravadas, mas a gravação delas só pode ser desativada, e áreas de trabalho gravadas não podem ser escolhidas para novas
[aprovações](/docs/remote-access/access-requests/). Um servidor independente, ou um sem operadores, as tem ativadas para
todas as organizações.

## Reproduzir {#replaying}

**Auditoria → Gravações**, no menu, lista as gravações, das mais recentes para as mais antigas, com o dispositivo, quem o usou e com qual conta, quando, por quanto tempo e com qual tamanho. Abra uma para reproduzi-la: reproduzir, pausar, de 1× a 8×, pular pausas longas e ir para qualquer ponto. A reprodução de uma área de trabalho começa pela imagem completa anterior ao ponto para o qual você vai.

* **Quem pode reproduzir:** os administradores, todas as gravações. Os membros de um grupo com a permissão `recordings`, as gravações dos dispositivos que eles podem acessar agora; as gravações de dispositivos excluídos, somente os administradores. Essa permissão é separada de todas as outras: poder abrir terminais não permite que ninguém os assista.
* **Gravações de uma aprovação:** um terminal ou uma área de trabalho aberto com a aprovação de um terminal ou de uma área de trabalho gravados guarda o ID da aprovação. A página da solicitação tem links para as gravações dela, para quem pode reproduzi-las (o solicitante, somente com a permissão `recordings`).
* **Quem pode excluir:** os administradores. Uma gravação que ainda está em andamento não pode ser excluída. Os arquivos da gravação de uma área de trabalho são excluídos primeiro, e depois a linha dela; se o armazenamento não responder, ela some da lista na hora e os arquivos são excluídos mais tarde.
* **Log de auditoria:** toda reprodução desde o início, e uma entrada por pessoa e gravação a cada 30 minutos para as outras partes, toda exclusão, as exclusões por retenção, o início de cada gravação e a gravação de uma área de trabalho que falhou antes do fim da sessão. Essas entradas só são gravadas enquanto o log de auditoria do servidor estiver ativado; em um servidor auto-hospedado, verifique `enable_audit_log` em `[api]` antes de contar com elas.
* **Tokens de API:** um token age como o seu usuário, com as permissões e os dispositivos atuais desse usuário. Um token somente leitura pode reproduzir; excluir requer um token de leitura e escrita.

### Selo {#seal}

Quando uma gravação termina, o servidor a sela: quem, qual dispositivo e conta, quando, como terminou, quantos blocos e bytes, e um hash encadeado sobre os blocos, criptografado com a chave própria da gravação. A reprodução mostra **Selada** quando a gravação ainda corresponde ao selo, e **Incompleta ou alterada** quando não corresponde, por exemplo quando uma linha ou um bloco foi alterado ou removido no banco de dados. Uma gravação cujo servidor parou antes do fim não tem selo e mostra **Não selada**. O mesmo acontece com uma cujo selo foi removido no banco de dados: uma sessão que terminou normalmente, com uma gravação não selada, merece uma olhada.

O selo da gravação de uma área de trabalho cobre a lista das partes dela, com a tag de autenticação de cada uma. Na reprodução, cada parte é lida do armazenamento, conferida com a sua tag e aberta com a chave da gravação; uma parte ausente, alterada, truncada, ou tirada de outra gravação ou organização não é mostrada, e a reprodução a identifica, junto com o que vem depois dela até a próxima imagem completa.

O selo mostra as alterações feitas pelo banco de dados. Ele não impede alguém que controla o servidor: com a chave do cofre, essa pessoa pode alterar uma gravação e selá-la de novo. Copie as gravações que precisam valer como evidência para um armazenamento que os administradores do servidor não possam alterar.

### Quem pode ler as gravações no Procy hospedado {#who-can-read-recordings-on-hosted-procy}

Os administradores da organização e os membros dela com a permissão `recordings`, como acima. Os operadores do Procy não têm como listar nem reproduzir as gravações de uma organização com as suas ferramentas. Um operador pode se tornar administrador de uma organização: isso aparece nos membros e no log de auditoria da organização, e cada reprodução fica no log de auditoria como a de qualquer pessoa. Onde as chaves do cofre vêm de um serviço de gerenciamento de chaves, como em um cluster configurado dessa forma, o banco de dados sozinho, ou uma cópia dele, não revela as gravações.

A reprodução trata a gravação como não confiável: os links nela não são abertos, ela não pode gravar na sua área de transferência nem alterar o título da janela, e nada do que você digita vai a lugar nenhum.

## Estados {#states}

| Estado | Significado |
| --- | --- |
| recording | A sessão está em andamento. |
| complete | Gravada até o fim. |
| truncated | Atingiu o limite de tamanho; o restante está faltando. |
| failed | Não pôde ser armazenada; o restante está faltando. |
| interrupted | O servidor dela parou sem fechá-la, por exemplo em uma falha. No máximo os últimos 5 segundos estão faltando (10 para uma área de trabalho). |

Um servidor que é parado ou atualizado normalmente fecha as suas gravações primeiro. Os terminais abertos terminam nesse momento, como sempre.

## Armazenamento, limites e exclusão {#storage-limits-and-deletion}

As gravações ficam no próprio banco de dados do servidor: `recordings.db` no diretório de dados de um servidor independente, ou o banco de dados Postgres de um cluster. Qualquer nó de um cluster pode reproduzir qualquer gravação. A saída é comprimida e armazenada em blocos de até 64 KiB, pelo menos a cada 5 segundos; um bloco contém no máximo 4 MiB de saída, então uma saída que se comprime muito bem gera poucos blocos. A saída de terminal se comprime bem: uma hora de trabalho típico ocupa de 50 a 500 KB, e exibir um log de 100 MB, cerca de 15 MB; 64 MB de `yes` ocupam 17 blocos e cerca de 350 KB.

* **Por sessão:** 50 MB armazenados por padrão, e 1 GB de saída antes da compressão. Ao passar de qualquer um dos dois, a gravação é truncada: com **Obrigatório**, a sessão termina.
* **Por organização:** 1 GB armazenado por padrão. Cada bloco conta meio kilobyte a mais do que armazena, pelo custo de uma linha. Quando o limite é atingido, as sessões obrigatórias não podem iniciar e as outras não são gravadas até que gravações sejam excluídas ou a retenção seja encurtada.

No procy.sh, os limites são 25 MB por sessão e 250 MB por organização.

As gravações de áreas de trabalho contam separadamente das de terminais, com limites próprios: 1 GB por sessão e 10 GB por organização por padrão. Cada parte conta 256 bytes a mais do que armazena. Ao passar da metade do seu limite, a gravação de uma área de trabalho tira no máximo uma imagem a cada 2 segundos e, ao passar de 80%, a cada 5 segundos, para que uma tela que muda o tempo todo atinja o limite mais tarde. Uma hora de área de trabalho ocupa de alguns MB (trabalho de escritório) a algumas centenas de MB (vídeo ou rolagem constante).

Cada gravação é criptografada com uma chave própria (AES-256-GCM), e essa chave, com a chave do cofre da organização. Em um servidor auto-hospedado com um cofre protegido por frase secreta, não é possível fazer nem reproduzir gravações enquanto o cofre estiver bloqueado: com **Obrigatório**, os terminais não iniciam nesse caso.

Excluir uma gravação, manualmente ou por retenção, exclui os seus blocos e a sua chave (e os arquivos, no caso da gravação de uma área de trabalho). Um servidor independente sobrescreve na hora o espaço que eles ocupavam no `recordings.db`. O Postgres o libera no próximo vacuum, que roda sozinho. Os backups do banco de dados mantêm uma gravação até esses backups expirarem.

O servidor conta o que cada organização armazena à medida que as gravações são gravadas e excluídas, e confere essa contagem com as próprias gravações a cada hora; uma diferença é corrigida e registrada no log.

### Um recordings.db danificado {#a-damaged-recordingsdb}

Um servidor independente cujo `recordings.db` não pode ser aberto ainda inicia, porque ele também fornece acesso remoto. Nesse caso, ele funciona sem gravações: nada é gravado nem reproduzido, as configurações não podem ser alteradas, o log dele diz `RECORDINGS ARE UNAVAILABLE` com o motivo, e as configurações de gravação da organização mostram o problema.

Os terminais só são recusados onde a gravação não pode ser dispensada. O servidor guarda uma cópia do modo de cada organização, com o momento em que foi escolhido, ao lado do banco de dados: `recording-modes.json`, gravado sempre que uma configuração muda e a cada hora, e a cada minuto enquanto a gravação dele estiver falhando (as configurações também mostram isso). Com o banco de dados ilegível:

| A cópia diz | Terminais |
| --- | --- |
| Obrigatório | recusados |
| Ativado | abertos, sem gravação, com um aviso |
| Desativado, ou a organização não está nela | abertos, como antes |
| nada: a cópia está ausente ou danificada | recusados, pois o modo não pode ser conhecido |

Uma cópia ausente significa "desativado" somente quando o `recordings.db` nunca foi usado: ele não existia, está vazio ou nunca recebeu as suas tabelas (a criação falhou, por exemplo com o disco cheio). Um servidor grava uma cópia vazia antes de criar o `recordings.db` pela primeira vez.

Para recuperar, restaure o `recordings.db` a partir de um backup, ou mova-o para outro lugar para começar sem gravações, e reinicie o servidor. Antes de aceitar um terminal, o servidor compara o banco de dados com a cópia: para cada organização, vale o modo escolhido por último, então nem um banco de dados novo nem um backup mais antigo desativam o **Obrigatório**, e uma alteração feita depois do backup não é desfeita. Quando não é possível diferenciá-los pelo horário, vale o modo mais restritivo. Um modo restaurado dessa forma fica no log (`RECORDING MODE RESTORED`) e no log de auditoria.

Contra o que a cópia não protege: **excluir os dois**, o `recordings.db` e o `recording-modes.json`, ou voltar para uma versão do servidor anterior à existência da gravação, faz todas as organizações começarem em **Desativado**. Mantenha os dois arquivos nos seus backups e verifique a configuração depois de uma mudança assim.

## Configurações do servidor {#server-settings}

Os servidores auto-hospedados podem alterar os limites no `rportd.conf`:

```toml
[recordings]
  ## Este servidor não grava nada. As organizações que exigem gravação não recebem terminais aqui; as gravações
  ## feitas antes ainda podem ser reproduzidas e excluídas.
  #disabled = false
  ## O máximo que uma gravação armazena, em MiB.
  #max_session_mb = 50
  ## O máximo de saída de uma sessão que é gravado, em MiB, antes da compressão.
  #max_session_output_mb = 1024
  ## O máximo que todas as gravações de uma organização armazenam, em MiB.
  #max_organization_mb = 1024
  ## O maior tempo pelo qual uma organização pode manter gravações, em dias.
  #max_retention_days = 3650
  ## A retenção de uma organização que não escolheu nenhuma, em dias.
  #default_retention_days = 90
  ## A menor retenção que uma organização pode escolher, em dias: o que as suas regras exigem manter.
  #min_retention_days = 1
  ## No máximo, imagens de uma área de trabalho por segundo: de 0.1 a 2.
  #desktop_rate = 1
  ## O máximo que a gravação de uma área de trabalho armazena, em MiB.
  #max_desktop_session_mb = 1024
  ## O máximo que todas as gravações de áreas de trabalho de uma organização armazenam, em MiB.
  #max_desktop_organization_mb = 10240
  ## A memória que todas as gravações de áreas de trabalho deste servidor podem ocupar, em MiB. Padrão: um quarto
  ## da memória da máquina, no mínimo 256.
  #desktop_memory_mb = 0
```

### Onde as gravações de áreas de trabalho são guardadas {#where-desktop-recordings-are-kept}

Servidor 0.38.0 e mais recentes. As gravações de áreas de trabalho remotas não ficam no banco de dados: uma hora pode ocupar centenas de MB. Cada parte é criptografada com a chave própria da gravação antes de ser gravada, então quem consegue ler o armazenamento vê apenas arquivos criptografados.

```toml
[recordings]
  ## "directory", "gcs" ou "none".
  #desktop_store = "directory"
  ## Para "directory": um caminho absoluto.
  #desktop_directory = "/var/lib/rport/desktop-recordings"
  ## Para "gcs": o bucket.
  #desktop_bucket = "<bucket>"
```

* **Um diretório** é o padrão em um servidor independente: `desktop-recordings` no diretório de dados. Os arquivos e diretórios são criados legíveis somente pelo usuário do servidor.
* **Um cluster** (`[storage] backend = "postgres"`) não guarda gravações de áreas de trabalho, a menos que um armazenamento seja definido. Com `"directory"`, defina `desktop_directory` e dê a todos os nós o mesmo diretório compartilhado nesse caminho, por exemplo uma montagem NFS. O armazenamento contém um ID aleatório (o arquivo `store-id`), criado pelo primeiro nó que o procura, para que um nó que não compartilhe o diretório possa ser identificado.
* **Um bucket do Google Cloud Storage** (`"gcs"`): o servidor usa a conta de serviço da própria máquina e não armazena nenhuma chave. A conta precisa de `storage.objects.create`, `get`, `list` e `delete` no bucket, por exemplo com o papel Storage Object User. Mantenha o bucket privado.

O servidor grava uma parte no máximo a cada 10 segundos enquanto a tela muda, e com mais frequência só enquanto mais de 2 MiB mudam em 10 segundos: cerca de 360 gravações por hora gravada, cerca de 600 durante uma rolagem sem pausa, nenhuma enquanto nada muda. Em um bucket, isso dá no máximo alguns décimos de centavo por hora gravada em operações de escrita. A cada 6 horas, um nó lista o armazenamento para excluir os arquivos que nenhuma gravação contabiliza (depois de um dia) e para concluir exclusões que pararam no meio.

Quando uma organização é excluída, os arquivos das gravações de áreas de trabalho dela são excluídos antes das linhas.

Ao iniciar, o servidor grava, lê e exclui um arquivo de teste no armazenamento. Se isso falhar, ele registra um erro que diz o que falhou, e as áreas de trabalho não podem ser gravadas nesse servidor até que o problema seja corrigido e o servidor reiniciado.

Gravar uma área de trabalho ocupa memória enquanto ela está em execução: até cerca de 100 MiB para 1920x1080 e 315 MiB para 3840x2160, a maior parte apenas enquanto chega uma imagem do tamanho da tela. Nas medições, uma área de trabalho de 1920x1080 ocupou cerca de 40 MiB, três ocuparam cerca de 105 MiB, e uma de 4096x2160, cerca de 140 MiB. O servidor reserva o máximo para cada área de trabalho que grava, devolve essa memória quando a gravação termina (inclusive uma que falha enquanto a área de trabalho continua aberta) e não grava mais do que cabe em `desktop_memory_mb`: um servidor com 2 GB de memória grava, por padrão, cinco áreas de trabalho de 1920x1080 ao mesmo tempo. Uma tela maior que 4096x2160 (mais do que o site pede) não é gravada.

A cada minuto, cada nó de um cluster grava o ID do seu armazenamento no banco de dados e o compara com os IDs que os outros nós ativos gravaram. Um nó que não grava nenhum (acabou de iniciar, o armazenamento dele falhou na verificação, não tem armazenamento ou está na 0.37) não conta. Quando os IDs diferem, como no caso de um nó adicionado depois com um diretório próprio, os nós que veem o armazenamento que a maioria dos nós vê continuam gravando; em caso de empate, a escolha recai sobre um armazenamento da mesma forma em todos os nós. Os outros registram no log de quais nós divergem, não gravam áreas de trabalho e não abrem nenhuma que precise ser gravada, até que isso seja corrigido. Se o banco de dados não responder, um nó mantém a sua última resposta.

Em um cluster, atualize todos os nós antes de ativar a gravação: nós de uma versão mais antiga não gravam e não recusam terminais nem áreas de trabalho que precisam ser gravados. A configuração das áreas de trabalho não pode ser ativada enquanto um nó estiver em uma versão anterior, ou enquanto um nó vir outro armazenamento. Um nó que executa somente o processo da API não aparece entre os nós ativos, então não pode ser comparado: dê a ele o mesmo armazenamento. Um terminal fica no nó que o abriu; com a afinidade de sessão do balanceador de carga, uma conexão interrompida volta para ele (veja [o terminal](/docs/remote-access/terminal/)).
