---
title: "Terminal SSH no navegador"
weight: 5
slug: terminal
source_hash: e49020e767853b84725760de4a11215920a95751cf32ef572b29b4666905ee09
---
{{< toc >}}

Abra um terminal em um dispositivo a partir de qualquer navegador, inclusive no celular. Você não precisa de cliente SSH, extensão ou aplicativo, nem de nenhuma porta aberta: a conexão usa a que o cliente Procy já mantém aberta.

## Abrir um terminal {#open-a-terminal}

Abra o dispositivo e clique em **Terminal**. A sessão abre em uma nova aba do navegador ou, no celular, em tela cheia na mesma aba. Se uma das [suas chaves SSH](#your-own-ssh-keys) ou uma credencial salva funcionar, você entra na hora. Caso contrário, o Procy pede um nome de usuário e uma senha, e oferece **Salvar neste dispositivo** se você tiver a permissão `vault`.

Se o servidor SSH pedir mais alguma coisa, como um código de uso único ou uma nova senha no lugar de uma expirada, o Procy mostra a pergunta dele. Uma senha salva só é usada para responder quando o servidor pede a senha.

O menu ao lado do botão tem **Outra conexão…** para outra porta, outro nome de usuário, uma das suas chaves SSH ou outra máquina na rede do dispositivo.

Os dispositivos Windows têm [**Área de trabalho remota**](/docs/remote-access/remote-desktop/) como botão principal. A maioria deles não tem servidor SSH, então **Terminal** só aparece no menu ao lado quando há uma credencial SSH salva para o dispositivo.

**Você precisa ter:** a permissão `tunnels` e acesso ao dispositivo (veja [permissões](/docs/hosted/permissions-model/)). **O dispositivo precisa de** um servidor SSH em execução. No Windows, esse é o recurso opcional "Servidor OpenSSH". O cliente Procy precisa permitir a conexão: a configuração `tunnel_allowed` dele vale para os terminais como vale para os túneis.

Um dispositivo cujo `rport.conf` tem `accept_from_server = false` não deixa o site entrar (veja [o que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). A página dele mostra então **Terminal** e **Arquivos** desativados, e o comando para entrar a partir do seu computador, pronto para copiar: `procy ssh NAME`, ou `procy rdp NAME` para um dispositivo Windows. Um terminal recusado mesmo assim mostra "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: …" e não é tentado de novo. Veja [conectar-se com o procy](/docs/remote-access/connecting-with-procy/).

Servidores SSH muito antigos, como os que só conhecem `diffie-hellman-group1-sha1` ou cifras CBC, são recusados porque a criptografia deles pode ser quebrada. Atualize-os, ou acesse-os a partir de outra máquina.

### Usar o seu próprio cliente SSH {#use-your-own-ssh-client-instead}

Escolha **Abrir no meu aplicativo SSH** no mesmo menu. O Procy abre um túnel para o seu endereço IP e inicia o seu cliente SSH com o nome de usuário salvo; veja [abrir um dispositivo no seu próprio aplicativo](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app). Para que o botão **Terminal** faça isso, defina **Abrir sessões em** em **Configurações → Perfil → Preferências**.

## Credenciais {#credentials}

Os dados de login de um dispositivo ficam na aba **Configurações → Credenciais e metadados**, no cartão **Credenciais**: um nome de usuário com uma senha ou uma chave privada, ou apenas um nome de usuário.

| Você quer | Você precisa de |
| --- | --- |
| abrir um terminal com uma credencial salva | `tunnels`, acesso ao dispositivo e fazer parte do grupo de usuários da credencial, se ela tiver um |
| ver uma senha salva, ou adicionar, alterar ou excluir credenciais | `vault` e o grupo de usuários da credencial, se ela tiver um |

* **Usar não é ver.** Alguém com `tunnels` pode entrar com uma senha salva sem que ela seja mostrada.
* **Cada vez que uma senha é mostrada**, isso é registrado no log de auditoria. As chaves privadas podem ser substituídas, mas nunca mostradas.
* **Uma senha salva só é enviada para o seu próprio endereço:** o próprio dispositivo, ou o host e a porta salvos com a credencial. A senha para outro endereço é sempre pedida.
* **A credencial padrão é tentada primeiro**, depois as outras, no máximo três tentativas. As suas próprias chaves SSH vêm antes delas e não contam como tentativas. Se você mesmo escolher uma credencial ou uma chave, só ela é tentada.
* **Um primeiro comando** salvo com uma credencial (na API: `first_command`) só é digitado no shell se o dispositivo não pediu nada além da própria senha ou chave privada da credencial. Ele não é executado quando você entrou com a sua própria chave, digitou uma senha ou um código de uso único, ou recebeu qualquer outra pergunta. O Procy não consegue saber se o dispositivo verificou a senha e também esperou a sua aprovação em um celular sem dizer nada: nesse caso, o comando é executado.
* As credenciais são excluídas junto com o dispositivo, e quando o dispositivo passa para outra organização.

{{< hint type=tip >}}
Quem controla o dispositivo pode capturar uma senha enviada a ele. Uma chave privada não tem esse problema, então prefira chaves.
{{< /hint >}}

### Mover as entradas `ssh-user` e `ssh-pass` {#move-ssh-user-and-ssh-pass-entries}

Versões anteriores guardavam o nome de usuário SSH em uma entrada do [cofre](/docs/automation/vault/) chamada `ssh-user`. Ela continua funcionando: um dispositivo sem credencial SSH a usa. Se também houver uma entrada `ssh-pass`, ela só é usada para pessoas com a permissão `vault`.

Para transformá-las em uma credencial, escolha **Mover para credenciais** na aba **Configurações → Credenciais e metadados** do dispositivo. Para a organização inteira, use a API. Veja primeiro o resultado de uma simulação:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/credentials/convert-legacy" \
  -H 'Content-Type: application/json' --data-raw '{"dry_run": true}' | jq
```

Depois execute com `"dry_run": false`. Os dispositivos que já têm uma credencial SSH são ignorados, então você pode executar de novo. As entradas antigas ficam até você excluí-las.

{{< hint type=important >}}
Mover uma senha permite que mais pessoas a usem: das que têm a permissão `vault` para todas que podem abrir túneis até o dispositivo. Defina um grupo de usuários na credencial para limitar isso.
{{< /hint >}}

## Arquivos {#files}

Em um terminal aberto, clique em **Arquivos** para ver os arquivos do dispositivo ao lado. Você pode abrir pastas, enviar e baixar arquivos, criar pastas, renomear e excluir. Para enviar, escolha os arquivos ou solte-os no painel. Também é possível digitar um caminho, como `/var/log` ou `~/backup`.

Ele usa a própria conexão SSH do terminal (SFTP), então você é o mesmo usuário que no terminal, com os mesmos direitos: `sudo` no terminal não muda o que o painel de arquivos pode fazer. O servidor SSH do dispositivo precisa oferecer SFTP, como o OpenSSH normalmente faz.

* **Os arquivos podem ter qualquer tamanho.** Até 4 transferências rodam ao mesmo tempo, e o terminal continua utilizável enquanto isso.
* **Mantenha o terminal aberto.** Uma transferência para quando o terminal dela termina, inclusive um download que o seu navegador mostra na própria lista. Uma transferência interrompida não pode ser retomada, apenas iniciada de novo.
* **Um envio está completo ou não está lá.** Até terminar, ele é um arquivo oculto com final `.part`, ao lado do seu lugar definitivo. Se o terminal terminar ou o dispositivo ficar offline no meio, esse arquivo fica; exclua-o você mesmo. A exceção: onde você pode gravar um arquivo, mas não a pasta dele, o próprio arquivo é gravado, e fica incompleto se o envio parar.
* **Substituir um arquivo exige confirmação.** O novo arquivo mantém as permissões do antigo. Renomear nunca substitui nada.
* **Somente pastas vazias podem ser excluídas.** Para uma pasta inteira, use `rm -r` no terminal.

As transferências contam para o limite de transferência do seu plano, assim como os dados do próprio terminal.

## As suas próprias chaves SSH {#your-own-ssh-keys}

Com uma chave sua, você entra como você mesmo, e nenhuma senha é compartilhada. Você a guarda em **Configurações → Perfil → Chaves SSH**, e ela funciona no terminal em todo dispositivo que conhece a metade pública dela.

1. Escolha **Gerar uma chave**, ou **Importar uma chave** que você já tem, no formato OpenSSH ou PEM. Uma chave do PuTTY (`.ppk`) precisa ser convertida antes: no PuTTYgen, escolha **Conversions → Export OpenSSH key**. Uma chave RSA precisa ter pelo menos 2048 bits.
2. Dê um nome a ela. Um **nome de usuário** só é necessário se você entra com o mesmo em todo lugar. Sem ele, o Procy usa o último que você usou no dispositivo e, depois, o da credencial padrão do dispositivo.
3. Coloque a chave pública nos seus dispositivos. Abra um terminal com uma credencial salva e escolha **Adicionar minha chave a este dispositivo** no menu dele: isso adiciona a chave ao `~/.ssh/authorized_keys` da conta em que você entrou. Ou copie a chave pública e adicione-a você mesmo, por exemplo no Windows, ou onde o `sshd_config` indicar outro arquivo.

Uma chave sua que funcionou no dispositivo recentemente é tentada primeiro; senão, a sua chave padrão, depois outra das suas e, por fim, a credencial do dispositivo. Se a sua chave não foi aceita, o terminal avisa e diz qual login funcionou. Nos cinco minutos seguintes, o Procy pode pular essa chave com esse nome de usuário neste dispositivo: um dispositivo pode bloquear quem é recusado com frequência demais. Pelo mesmo motivo, ele pula as suas chaves por alguns segundos quando vários logins em um dispositivo acabaram de falhar. Escolha a chave no formulário de login para tentá-la mesmo assim. Nesse caso, a tentativa, assim como uma senha digitada, pode esperar até 15 segundos antes de ser enviada.

### Usar com o procy ssh {#use-with-procy-ssh}

Uma chave com a opção **o procy ssh pode entrar com esta chave** ativada também serve para entrar com o `procy ssh` no seu computador. A chave privada fica no servidor: quando o seu cliente SSH entra, o Procy assina essa única solicitação para ele. Uma chave gerada vem com a opção ativada; uma importada, que você talvez use em outros lugares também, vem com ela desativada até você ativá-la. O Procy só assina uma solicitação para entrar em um dispositivo ao qual você pode se conectar naquele momento, no máximo 20 por minuto por chave, e registra cada uma no log de auditoria. Para uma chave com frase secreta, o `procy ssh` pede a frase.

### Quem pode usar uma chave {#who-can-use-a-key}

Somente você, quando está conectado ao Procy. A chave privada é guardada criptografada no servidor e nunca é mostrada nem enviada a ninguém, nem a você nem aos dispositivos. Os tokens de API não podem usar as suas chaves.

* **Os administradores** podem ver o nome, a impressão digital e quando uma chave foi usada pela última vez, e podem removê-la (**Configurações → Usuários → Chaves SSH**). Eles não podem usá-la.
* **Se outra pessoa pudesse entrar como você, as suas chaves sem frase secreta são removidas.** O Procy as exclui quando:
  * um administrador redefine a sua senha, altera as suas configurações de dois fatores ou desvincula a sua conta Google ou Microsoft;
  * um administrador permite que você mantenha uma senha que você precisava trocar;
  * o seu nome de login muda, mesmo que você mesmo o altere;
  * você altera a sua senha ou as configurações de dois fatores com um token de API ou autenticação básica, sem estar conectado;
  * você altera uma senha que outra pessoa lhe deu, ou que você escolheu antes de o seu servidor ter este recurso, em uma sessão diferente daquela que adicionou as chaves. O formulário de senha no seu perfil cita as chaves que isso exclui e diz quantas exclui nas suas outras organizações.
* **Confira as chaves que sobraram** depois de alterar uma senha que alguém lhe deu. Quem entrou com ela pode ter adicionado uma chave com uma frase secreta própria. Exclua o que você não reconhece, e nunca a adicione a um dispositivo.
* **Talvez você precise de uma frase secreta.** Outra pessoa pode saber a sua senha se um administrador a deu a você, ou se você a escolheu antes de o seu servidor ter este recurso: nesse caso, o Procy recusa uma chave sem frase secreta. Dê uma frase secreta à chave, o que também mantém as chaves que você já tem. Ou altere a senha primeiro e adicione a chave antes de sair; isso exclui as suas chaves anteriores sem frase secreta, em todas as suas organizações. Depois que você entrar de novo, o mesmo vale para a próxima chave: o Procy não consegue saber se você escolheu a senha ou se a recebeu de alguém.
* **A sua primeira chave sem frase secreta encerra as suas outras sessões.** Se o Procy disser que você entrou antes de a sua forma de entrar ser alterada, saia e entre de novo. Essa também é a mensagem se o servidor não conseguiu registrar como você entrou, o que o log dele informa.
* **Uma frase secreta** protege a chave mesmo nesses casos, e também em uma cópia roubada dos dados do servidor. O Procy não a armazena: o terminal a pede e pode memorizá-la até você fechar ou recarregar a aba. Ela não pode ser recuperada nem alterada. Se você a esquecer, exclua a chave e adicione uma nova.
* **Cada organização tem a sua própria cópia.** Com **Adicionar também às minhas outras organizações**, você a adiciona a todas de uma vez. As suas chaves em uma organização são excluídas quando você sai dela.

Exclua usuários na interface web ou pela API. Em um servidor independente, `rportd user delete`, ou excluir um usuário diretamente no banco de dados de usuários, não atinge as sessões e chaves dele, que alguém que receber o mesmo nome de usuário mais tarde encontraria.

Excluir uma chave não encerra os terminais abertos nem os painéis de arquivos deles, e os dispositivos mantêm a chave pública até você removê-la do `authorized_keys` deles.

## Configurações {#settings}

Tamanho da fonte, cores, cursor, histórico de rolagem, cópia ao selecionar e suporte a leitores de tela ficam nas configurações do próprio terminal e, como padrão para todos os terminais, em **Configurações → Perfil → Preferências**.

## Quando a conexão cai {#when-the-connection-drops}

Uma sessão continua por 5 minutos sem o seu navegador, por exemplo quando um celular bloqueia a tela ou muda de rede. A aba se reconecta sozinha e continua de onde parou, e recarregá-la também.

Uma sessão termina quando:

* você clica em **Desconectar** ou sai do shell;
* você sai da conta, perde a permissão ou o acesso ao dispositivo, ou a sua organização é suspensa (em até um minuto);
* nada foi enviado em nenhum sentido por 30 minutos, ou você não digitou nada por 12 horas;
* o servidor reinicia ou o dispositivo fica offline.

Cada usuário pode ter 10 sessões abertas, somando terminais e áreas de trabalho remotas. Use `screen` ou `tmux` no dispositivo para trabalhos que precisam sobreviver a uma sessão.

## Quando a identidade do dispositivo mudou {#when-the-devices-identity-changed}

O Procy memoriza a chave de host SSH de cada dispositivo na primeira vez que se conecta. Se a chave for diferente depois, o Procy para antes de enviar uma senha e mostra as duas impressões digitais. Isso é esperado depois que o dispositivo foi reinstalado. Se não foi, descubra o motivo primeiro. Aceitar a nova chave requer a permissão `vault`.

## Gravação {#recording}

Uma organização pode gravar os seus terminais no navegador: o que a tela mostra, incluindo o texto digitado que o shell ecoa, e os tamanhos do terminal. O terminal avisa antes de se conectar, e a barra dele mostra **Gravada**. Comandos, scripts, o painel de arquivos, unidades, áreas de trabalho remotas e conexões por `procy connect`, `ssh` ou um túnel não são gravados. Veja [gravar sessões de terminal](/docs/remote-access/session-recording/).

## Log de auditoria {#audit-log}

O log de auditoria registra o início e o fim de cada sessão, com o usuário, o dispositivo e a credencial ou a impressão digital da chave SSH. Adicionar, usar e excluir uma chave SSH também é registrado. O que foi digitado ou mostrado não é registrado. Cada arquivo enviado, baixado, renomeado ou excluído no painel de arquivos aparece com o caminho e o tamanho, mesmo que a transferência tenha falhado; o conteúdo não é registrado. A conexão também aparece na [atividade dos túneis](/docs/remote-access/tunnel-activity/) com o seu endereço IP.

## Configurações auto-hospedadas {#self-hosted-settings}

O terminal não precisa de configuração. Para alterar por quanto tempo as sessões podem ficar sem uso, defina na seção `[server]` do `rportd.conf`:

```toml
[server]
  ## encerrar uma sessão após esse tempo sem tráfego em nenhum sentido
  remote_session_idle_timeout = "30m"
  ## encerrar uma sessão após esse tempo sem entrada
  remote_session_input_timeout = "12h"
```

Atrás de um proxy reverso, deixe os websockets em `/api/v1/ws/` ficarem abertos por bastante tempo, por exemplo com `proxy_read_timeout 24h;` no nginx. Um proxy que os corta antes só causa uma breve reconexão.

Para o painel de arquivos, o proxy precisa repassar os arquivos à medida que chegam, sem limite de tamanho e sem fazer a sua própria cópia. No nginx:

```nginx
location /api/v1/remote-sessions/ {
  proxy_pass http://127.0.0.1:3000;
  client_max_body_size 0;
  proxy_request_buffering off;
  proxy_buffering off;
}
```

Antes de atualizar um servidor que guarda os seus dados em SQLite, copie `clients.db` e `api_sessions.db` do diretório de dados dele: uma versão mais antiga não inicia com os arquivos atualizados.

Em um servidor independente, o [cofre](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) precisa estar desbloqueado para usar ou salvar senhas e chaves, inclusive as suas próprias chaves SSH. Enquanto ele estiver bloqueado, o Procy pede a senha.

Se você alterar a senha ou o endereço de dois fatores de um usuário com o comando `rportd user` ou no banco de dados de usuários, as chaves SSH desse usuário sem frase secreta deixam de servir a partir daí, em todas as organizações, e são excluídas na próxima vez em que forem consultadas. Ativar ou desativar o login de dois fatores na configuração tem o mesmo efeito para os usuários que têm um endereço ou um autenticador salvo.

Em um [cluster](/docs/self-hosting/postgres/), atualize os processos de dispositivos antes dos processos de API. Até lá, o terminal informa que o servidor está sendo atualizado. Atualize todos os processos de API antes que as pessoas adicionem chaves SSH: um processo mais antigo não as exclui quando redefine uma senha. Com vários processos de API, o balanceador de carga precisa enviar um navegador sempre para o mesmo processo (afinidade por cookie); caso contrário, uma sessão interrompida não pode ser retomada e o painel de arquivos não encontra o seu terminal.
