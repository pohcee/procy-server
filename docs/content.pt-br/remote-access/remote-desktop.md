---
title: "Área de trabalho remota no navegador"
weight: 6
slug: remote-desktop
source_hash: 6875b6253802b0891ca54e3142373c059d7af3533a0ea56d6c16639a671609df
---
{{< toc >}}

Use a área de trabalho de um dispositivo Windows, ou de um dispositivo Linux com `xrdp`, em qualquer navegador, inclusive no celular. Você não precisa de aplicativo, extensão nem túnel, e o dispositivo não precisa de nenhuma porta aberta.

O Procy hospedado mostra esse recurso onde ele está disponível. Um servidor auto-hospedado precisa do `guacd` uma única vez, veja [áreas de trabalho remotas no seu próprio servidor](/docs/self-hosting/remote-desktop/).

## Abrir uma área de trabalho remota {#open-a-remote-desktop}

Abra o dispositivo e clique em **Área de trabalho remota**. **Outra conexão…**, no menu ao lado, serve para outra porta, outro nome de usuário ou outra máquina na rede do dispositivo.

No Linux e no macOS, o botão abre um terminal. Nesse caso, o menu tem **Área de trabalho remota** se o dispositivo tiver uma credencial RDP, e **Outra conexão…** sempre oferece esse tipo.

Se o dispositivo tiver uma [credencial](/docs/remote-access/terminal/#credentials) salva do tipo RDP, você entra na hora. Caso contrário, o Procy pede um nome de usuário e uma senha, e oferece **Salvar neste dispositivo** se você tiver a permissão `vault`. Escreva uma conta de domínio como `DOMÍNIO\nome` ou `nome@domínio`. As [chaves SSH](/docs/remote-access/terminal/#your-own-ssh-keys) servem somente para terminais: elas não entram em uma área de trabalho remota.

**Você precisa ter:** a permissão `tunnels` e acesso ao dispositivo (veja [permissões](/docs/hosted/permissions-model/)).

**O dispositivo precisa ter:**

* **Windows:** a Área de Trabalho Remota ativada (**Configurações → Sistema → Área de Trabalho Remota**). O Windows Home não tem esse recurso. A conta precisa ter permissão para entrar remotamente e ter uma senha.
* **Linux:** `xrdp`.
* O cliente Procy precisa permitir a conexão: a configuração `tunnel_allowed` dele vale aqui como vale para os túneis.

Um dispositivo cujo `rport.conf` tem `accept_from_server = false` não deixa o site entrar (veja [o que o dispositivo aceita](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). A página dele mostra então **Área de trabalho remota** desativada, com o comando para usar a partir do seu computador: `procy rdp NAME`. Ele abre o seu próprio aplicativo de área de trabalho remota e não precisa de SSH, nem no seu computador nem no dispositivo. Uma área de trabalho recusada mesmo assim mostra "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: procy rdp NAME." Veja [conectar-se com o procy](/docs/remote-access/connecting-with-procy/).

O Windows tem uma área de trabalho para cada usuário: se você entrar como alguém que já está conectado em outro lugar, inclusive na própria máquina, você assume essa área de trabalho.

## Teclado, mouse e área de transferência {#keyboard-mouse-and-clipboard}

* **Tamanho.** A área de trabalho acompanha o tamanho da sua janela. Um tamanho fixo pode ser definido nas configurações; **Tamanho real**, no menu, mostra a área de trabalho sem redimensionar.
* **Teclas.** As teclas vão para a área de trabalho. As que o seu navegador ou sistema reserva para si, como Ctrl+Alt+Del, Alt+Tab e a tecla Windows, estão no menu do botão de teclado. No Mac, Command com C, V, X, A ou Z funciona como Ctrl.
* **Layout do teclado.** O layout nas configurações precisa ser o da área de trabalho remota. A primeira escolha é feita a partir do idioma do seu navegador. Um layout definido na credencial tem prioridade.
* **Saia da área de trabalho** só com o teclado: pressione Ctrl, Alt e Shift juntos e solte. O foco passa para a barra no topo.
* **Área de transferência.** Cole com Ctrl+V: só então o texto da sua área de transferência vai para a área de trabalho. Quando um texto é copiado na área de trabalho, o Procy pergunta antes de substituir a sua área de transferência. **Sempre** deixa de perguntar até a aba ser fechada. Somente texto, até 256 KB; arquivos e imagens não são copiados.
* **O som** fica desligado até você ativá-lo nas configurações.

### No celular ou tablet {#on-a-phone-or-tablet}

| Gesto | Move o ponteiro (padrão) | Toque direto |
| --- | --- | --- |
| mover um dedo | move o ponteiro, como em um touchpad | move a imagem, ou rola se ela estiver inteira à vista |
| tocar | clica onde está o ponteiro | clica ali |
| segurar, ou tocar com dois dedos | clique com o botão direito | clique com o botão direito |
| segurar e depois mover | arrasta | arrasta |
| dois dedos | rolar, ou dar zoom com o gesto de pinça | rolar, ou dar zoom com o gesto de pinça |

A barra na parte de baixo tem o teclado, o modo de apontar e as teclas que um celular não tem.

## Configurações {#settings}

O botão de configurações altera a janela aberta. **Salvar como meu padrão** mantém a configuração para todas elas; os padrões também ficam em **Configurações → Perfil → Preferências**.

## Quando a conexão cai {#when-the-connection-drops}

A aba se reconecta sozinha, e recarregá-la também reconecta. Para isso, o Procy entra novamente, por até 5 minutos, com a senha que você usou. Ela fica guardada somente na memória do servidor. Se era uma credencial salva que foi alterada ou excluída nesse meio-tempo, ou que você não pode mais usar, a sessão termina.

Os programas na área de trabalho normalmente continuam em execução depois que uma sessão termina, porque a máquina mantém a área de trabalho. Para fechá-los, saia da conta na própria área de trabalho.

Uma sessão termina quando:

* você clica em **Desconectar** ou sai da conta na área de trabalho;
* outra pessoa entra na mesma área de trabalho;
* você sai do Procy, perde a permissão ou o acesso ao dispositivo, ou a sua organização é suspensa (em até um minuto);
* nada mudou na tela e ninguém fez nada por 30 minutos, ou você não fez nada por 12 horas;
* o servidor reinicia ou o dispositivo fica offline.

Terminais e áreas de trabalho remotas contam juntos: cada usuário pode ter 10 abertos. O servidor também tem um limite para áreas de trabalho remotas, e um usuário ou uma organização recebe apenas uma parte dele. Quando ele é atingido, o Procy avisa. Nesse caso, uma área de trabalho cuja aba foi fechada abre espaço para uma nova após 30 segundos.

## É mesmo aquela máquina? {#is-it-really-that-machine}

As máquinas com Área de Trabalho Remota têm um certificado. O Procy o memoriza na primeira vez, como faz com as chaves de host SSH, e o verifica **antes** de enviar uma senha. Se ele for diferente, o Procy para e mostra as duas impressões digitais.

O Windows renova o seu certificado sozinho, por padrão a cada 6 meses, então isso vai acontecer sem que haja um ataque. Compare a nova impressão digital com a da máquina: execute isto nela, no PowerShell, como administrador.

```powershell
$t = (Get-CimInstance -Namespace root/cimv2/TerminalServices Win32_TSGeneralSetting).SSLCertificateSHA1Hash
$c = Get-ChildItem Cert:\LocalMachine -Recurse | Where-Object Thumbprint -eq $t | Select-Object -First 1
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData)).Replace('-', ':').ToLower()
```

Aceitar o novo certificado requer a permissão `vault`. Um certificado da sua própria autoridade certificadora, que você mesmo renova, evita surpresas.

### Autenticação no nível da rede (NLA) {#network-level-authentication-nla}

Com a NLA, a senha é comprovada para a máquina e verificada antes de uma área de trabalho ser iniciada. O Windows a usa, a menos que alguém a tenha desativado. O Procy a exige para o Windows e para máquinas atrás de um dispositivo, e não envia a senha sem ela.

O `xrdp` não tem NLA. A senha passa então pela conexão criptografada até a máquina cujo certificado foi verificado. O Procy aceita isso para um dispositivo Linux. Para outra máquina, ou para um Windows sem NLA, permita isso na credencial (**Permitir uma máquina sem NLA**) ou em **Outra conexão…**. Ativar a NLA é melhor.

Sem NLA, o Procy não consegue saber se a senha que você digitou estava certa. Se você salvá-la e ela estiver errada, a área de trabalho a pedirá de novo: altere-a na aba **Configurações → Credenciais e metadados** do dispositivo. Pelo mesmo motivo, uma senha assim nunca substitui uma que já esteja salva.

Máquinas que oferecem somente a criptografia RDP antiga, sem TLS, são recusadas.

{{< hint type=tip >}}
Quem controla o dispositivo pode capturar uma senha digitada na área de trabalho dele e, sem NLA, também uma senha enviada a ele. Use uma conta apenas com os direitos necessários.
{{< /hint >}}

## Com a aprovação de uma área de trabalho gravada {#with-an-approval-of-a-recorded-desktop}

Em um dispositivo que precisa de [uma solicitação de acesso aprovada](/docs/remote-access/access-requests/), a aprovação de uma [área de trabalho remota gravada](/docs/remote-access/access-requests/#recorded-remote-desktop-only) abre a área de trabalho aqui, e somente aqui: ela é sempre gravada, mesmo onde a organização não grava áreas de trabalho, e você é avisado antes que qualquer coisa seja mostrada. Se o servidor não puder gravá-la agora, a área de trabalho não abre e você vê o motivo. Ela termina quando a gravação para ou quando a aprovação termina. A área de transferência fica desativada nos dois sentidos, já que não é gravada. VNC, `procy rdp` e túneis continuam fechados com uma aprovação assim.

## Log de auditoria {#audit-log}

O log de auditoria registra o início e o fim de cada sessão, com o usuário, o dispositivo e a credencial. O que foi digitado nunca é registrado; o que foi mostrado só é registrado quando a organização [grava as áreas de trabalho remotas](/docs/remote-access/session-recording/#remote-desktops). A conexão também aparece na [atividade dos túneis](/docs/remote-access/tunnel-activity/) com o seu endereço IP.

## Se não funcionar {#if-it-doesnt-work}

* **Nenhuma área de trabalho remota respondeu:** verifique se a Área de Trabalho Remota está ativada, se a porta está certa (3389) e se o firewall do dispositivo e o `tunnel_allowed` do cliente deixam a conexão passar.
* **Login não aceito:** verifique o nome de usuário, o domínio e a senha. A conta precisa estar no grupo "Usuários da Área de Trabalho Remota" ou ser administradora, e não pode ter uma senha vazia ou expirada. O `xrdp` mostra a sua própria janela de login em vez dessa mensagem.
* **Sem autenticação no nível da rede:** ative a NLA na máquina, ou veja acima.
* **Caracteres errados:** o teclado nas configurações precisa ser o layout da área de trabalho remota.
* **O servidor está ocupado:** o limite de áreas de trabalho remotas do servidor foi atingido. Tente de novo mais tarde, ou pergunte a quem administra o servidor.

### O que não é suportado {#what-isnt-supported}

Máquinas que repassam a conexão para outra máquina ou pedem uma segunda conexão: farms com um agente de conexão (connection broker) e o login remoto do GNOME (`gnome-remote-desktop`). Abra diretamente a máquina final, ou use um aplicativo seu.

Para usar um aplicativo seu, escolha **Abrir no meu aplicativo de área de trabalho remota** no menu do dispositivo.
