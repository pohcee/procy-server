---
title: "Agentes de IA (MCP) com acesso controlado"
weight: 60
slug: agent-access
source_hash: c7f57b3faeeee7e9a34164796f24886d95126b564c773080500ac3b574394ebf
---
{{< toc >}}

O acesso de agentes de IA permite que um agente de IA, como o Claude, um assistente no seu editor ou um agente próprio, faça algumas coisas escolhidas nos
seus dispositivos e nada mais. Um administrador publica **ferramentas** com nome; o agente se conecta ao endpoint
[MCP](https://modelcontextprotocol.io) do servidor com um token e vê e usa exatamente as ferramentas publicadas para ele. Toda chamada
fica no log de auditoria, as chamadas arriscadas aguardam a aprovação de uma pessoa, e um único botão para todos os agentes de uma vez.

O recurso fica desativado até um administrador ativá-lo, e nada fica disponível para um agente até ser publicado para ele.

## Como as peças se encaixam {#how-it-fits-together}

- Um **agente** é a identidade própria de um agente de IA, com os próprios tokens e limites. Ele não é um usuário: não tem senha nem
  direitos de usuário, e não pode entrar na interface web nem usar a API. Em solicitações de acesso e históricos de tarefas, ele aparece como
  `agent:<name>/<id>` (nenhum login pode começar com `agent:`).
- Uma **ferramenta** é uma coisa que um agente pode fazer, em dispositivos que você escolhe um a um:
  - um **script** da biblioteca, na versão que você escolher, com **parâmetros** que você declara (tipo, comprimento, padrão, valores
    permitidos), ou
  - **requisições HTTP** para um serviço alcançado pelos dispositivos (por exemplo, uma API web local em `127.0.0.1:8080`),
    limitadas aos métodos e prefixos de caminho que você escolher, com cabeçalhos cujos valores vêm do cofre.
- Uma **chamada** é um uso de uma ferramenta por um agente. As chamadas ficam listadas em **Agentes de IA → Atividade** e no log de auditoria.

Os agentes nunca veem dispositivos, ferramentas ou qualquer outra coisa que não tenha sido publicada para eles, nem mesmo os nomes.

## Ativar {#turn-it-on}

Os administradores abrem **Configurações → Agentes de IA**:

1. Ative o **acesso de agentes** para a organização.
2. Em **Agentes**, crie um agente, por exemplo `triage`. Os limites dele têm como padrão 30 chamadas por minuto e 2 simultâneas.
3. Crie um **token** para ele e copie-o: ele é mostrado uma única vez. Dê a ele uma data de expiração, se puder.
4. Em **Ferramentas**, publique uma ferramenta para o agente (veja abaixo).
5. Em **Conectar**, copie a configuração para o cliente do agente.

## Publicar um script {#publish-a-script}

Escolha um item da biblioteca, a versão a executar, os dispositivos e os agentes. A ferramenta executa exatamente essa versão: editar o
item depois não muda nada até um administrador publicar a ferramenta de novo com a nova versão (o editor oferece isso).
Se o item ou a versão forem excluídos, a ferramenta para de funcionar em vez de executar outra coisa.

Declare os parâmetros do script. Cada valor chega ao script como uma variável chamada `PROCY_PARAM_<NAME>`, definida no início do
script e com as aspas adequadas para o shell dele:

| Dispositivo | Script | Variável |
| --- | --- | --- |
| Linux, macOS | `sh`, `bash`, `dash`, `zsh`, `ksh` (também um interpretador vazio com uma linha `#!` desse tipo) | `$PROCY_PARAM_SERVICE` |
| Windows | PowerShell | `$PROCY_PARAM_SERVICE` |
| Windows | `cmd` | `%PROCY_PARAM_SERVICE%` |

```sh
#!/bin/sh
# reinicia um serviço indicado pelo agente (um parâmetro "service", padrão [a-z0-9-]+)
systemctl restart "$PROCY_PARAM_SERVICE"
```

O Procy confere cada valor com a declaração dele antes de qualquer execução e recusa valores que um shell poderia interpretar como
código: quebras de linha e caracteres de controle em todos os casos, caracteres fora do ASCII para o PowerShell e, para o `cmd`, qualquer coisa além de
letras, dígitos, espaços e `_ . , : @ + = / \ -`. Um script cujo interpretador o Procy não sabe proteger com aspas (por exemplo, Python)
só pode ser publicado sem parâmetros. Mesmo assim, escreva scripts que usem as variáveis como dados: coloque-as entre aspas e não
as passe para `eval`, `Invoke-Expression` ou outro shell. As aspas não impedem que um valor seja lido como opção
ou caminho pelo comando que o recebe: um valor que começa com `-` (`--force`) é uma opção para a maioria dos comandos, e `..`
ou `\` (permitido para `cmd`) podem sair de uma pasta. Dê aos parâmetros um padrão que recuse o que o script não espera, como
`[a-z0-9][a-z0-9-]*`, e coloque `--` antes dos valores em linhas de comando que aceitem isso.

O editor de ferramentas avisa quando a versão escolhida roda como root (ou como administrador): a chamada de um agente pode então fazer
tudo o que o script faz com esses direitos.

Nunca use parâmetros para segredos: um agente os envia, e o script que o Procy envia ao dispositivo os define no início, então
o valor fica no comando da tarefa, que o servidor guarda no histórico de tarefas do dispositivo (membros que podem executar comandos
conseguem lê-lo), e o dispositivo o mostra na lista de processos enquanto ele roda. Marque um parâmetro como **sensível** para manter o valor dele
fora do log de auditoria, da lista de atividade do Procy e do que é mostrado aos aprovadores; o histórico de tarefas ainda o contém.

## Publicar requisições HTTP {#publish-http-requests}

Informe o host e a porta do serviço como o dispositivo os vê (`127.0.0.1` por padrão), se é HTTPS ou não, os **métodos** (`GET` e
`HEAD`, a menos que você adicione outros) e os **prefixos de caminho** que um agente pode usar, por exemplo `/api/v1/status/`. O Procy recusa caminhos
que saem dos prefixos, inclusive por meio de `..`, caracteres codificados ou um segundo host, e nunca segue um redirecionamento, para que um
serviço não possa mandar a requisição do agente para outro lugar.

Os cabeçalhos vindos do cofre (por exemplo `Authorization: Bearer <value>`) são adicionados pelo servidor. Um agente nunca vê os
valores deles: o Procy os remove do que o serviço responde, também quando codificados. Um valor precisa ter pelo menos 6 caracteres; o Procy
o lê com o grupo do cofre que ele tinha quando a ferramenta foi publicada, então mover o valor para outro grupo faz a ferramenta parar.

As respostas são cortadas em 64 KiB, a menos que você escolha mais (até 1 MiB), e uma requisição tem 30 segundos, a menos que você escolha até 120.

## Aprovações {#approvals}

Cada ferramenta diz quais chamadas precisam da aprovação de uma pessoa:

- **Aprovação para cada chamada**, o padrão para scripts.
- **Aprovação para escritas**, o padrão para ferramentas HTTP: métodos que não sejam `GET` e `HEAD`.
- **Sem aprovação**: só para scripts e requisições que não podem causar nenhum dano.

A solicitação no Procy mostra ao aprovador o agente, a ferramenta, o que seria executado e cada argumento por inteiro: para um script,
o valor de cada parâmetro; para uma requisição HTTP, o método, o caminho inteiro e o corpo exato. Caracteres de controle e de formatação
invisíveis são escritos por extenso (`<U+202E>`), um `<U+` enviado pelo agente é escrito `<U+003C>U+` para que não se passe
por um deles, e os caracteres fora do ASCII são marcados, para que o aprovador leia o que seria enviado. Os únicos valores não mostrados são
os de parâmetros sensíveis: o aprovador vê que o agente escolheu um valor e quantos caracteres ele tem. O e-mail
aos aprovadores cita só o agente e o dispositivo e aponta para a solicitação no Procy: nada do que a chamada envia está nele.

Uma chamada que precisa de aprovação envia no máximo 16 KB no total (os argumentos, o caminho e o corpo, como são mostrados ao aprovador), ou
é recusada com o motivo: exceto pelos valores sensíveis, o Procy nunca pede a uma pessoa que aprove o que não consegue mostrar
por inteiro. A solicitação de um agente só pode ser aprovada na página dela, abaixo dos detalhes: a lista de solicitações oferece **Revisar**
para ela, não **Aprovar**, e o servidor recusa uma aprovação que não venha com os detalhes que a página mostrou (uma página mais antiga
é instruída a recarregar). O Procy esquece os detalhes assim que a chamada é executada ou a solicitação é negada, cancelada ou
expira (em cerca de um minuto) e, no máximo, depois de um dia.

Uma chamada que precisa de aprovação não é executada. O Procy registra uma [solicitação de acesso](/docs/remote-access/access-requests/) que cita
o agente, a ferramenta e os argumentos (os sensíveis ocultos) e responde ao agente que a chamada aguarda aprovação,
com um `call_id`. Quando uma pessoa aprova, o agente chama a ferramenta de novo com exatamente os mesmos argumentos, e ela é executada
uma vez: a aprovação termina depois dessa chamada. Outra chamada, ou a mesma ferramenta com outros argumentos, precisa da própria aprovação. O
agente pode perguntar à ferramenta integrada `procy_call_status` se a chamada dele foi decidida.

Em um dispositivo de um grupo de clientes que exige solicitações de acesso aprovadas, um agente também precisa de uma aprovação antes das chamadas que
não precisam de aprovação própria: ele pede uma hora no dispositivo (ou no serviço), ou a aprovação mais longa do grupo, se for menor,
e as chamadas dele rodam até a aprovação terminar. Só uma solicitação de tempo como essa conta: uma aprovação para uma chamada permite que essa chamada
rode uma vez e nada mais, mesmo enquanto dura. Editar ou excluir uma ferramenta encerra as aprovações das chamadas dela e cancela
as que estão aguardando.

Quem aprova é definido pelas configurações de solicitação de acesso dos grupos de clientes; em dispositivos sem elas, os administradores decidem. Só
uma pessoa com login na interface web pode aprovar.

Um agente não pode usar um dispositivo de um grupo de clientes que só permite aprovações de sessões gravadas (um
[terminal gravado](/docs/remote-access/access-requests/#recorded-terminal-only), uma
[área de trabalho remota gravada](/docs/remote-access/access-requests/#recorded-remote-desktop-only) ou ambos): ele não pode pedir
ali, e uma aprovação que ele recebeu antes de a configuração ser ativada não permite mais que uma chamada seja executada.

As aprovações de um agente terminam, e as solicitações dele que estão aguardando são canceladas, quando o agente é desativado ou excluído, quando o último
token dele é excluído e quando o acesso de agentes é desativado; uma solicitação que o agente estava registrando nesse meio-tempo também é cancelada. Um agente
pede como `agent:<name>/<id>`, então um agente criado depois com o mesmo nome não tem nenhuma das aprovações de um antigo. Um agente pode
ter no máximo 10 solicitações aguardando e fazer 100 por dia; além disso, as chamadas que precisam de aprovação são recusadas, com o
motivo, por um tempo.

## Conectar um agente {#connect-an-agent}

O endpoint é `https://<your server>/api/v1/mcp` (mostrado em **Agentes de IA → Conectar**). Os agentes enviam o token como
`Authorization: Bearer <token>`.

Com o **Claude Code**:

```sh
claude mcp add --transport http procy https://procy.example.com/api/v1/mcp \
  --header "Authorization: Bearer <token>"
```

**Claude** (web, desktop): em **Settings → Connectors**, adicione um conector personalizado com o endpoint como URL e adicione o
cabeçalho `Authorization` com o valor `Bearer <token>` nas configurações avançadas dele.

**VS Code** (`.vscode/mcp.json`; o VS Code pede o token uma vez e o guarda):

```json
{
  "inputs": [{ "type": "promptString", "id": "procy-token", "description": "Procy agent token", "password": true }],
  "servers": {
    "procy": {
      "type": "http",
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer ${input:procy-token}" }
    }
  }
}
```

**Cursor** (`~/.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "procy": {
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Outros clientes que falam MCP sobre Streamable HTTP também funcionam: o endpoint atende a versão de protocolo `2026-07-28` e as
anteriores, de `2025-03-26` a `2025-11-25`.

## Parar agentes {#stop-agents}

- **Parar todos os agentes**: desative o acesso de agentes em **Configurações → Agentes de IA**. Todos os nós recusam novas chamadas na hora, e as chamadas
  em andamento são paradas em segundos.
- Desative ou exclua um agente, ou exclua o token dele: o mesmo, para aquele agente.
- Despublique uma ferramenta, ou altere-a: as chamadas dela em andamento são paradas.

Um agente pode enviar 300 requisições por minuto, contadas em todos os nós, incluindo as recusadas; acima disso, o endpoint responde
`429` até o minuto seguinte (cada nó se lembra disso, então não conta essas requisições). Um login malsucedido (um token
errado) não é contado contra um endereço: os tokens de agente contêm um segredo de 256 bits que não pode ser adivinhado, e bloquear um endereço trancaria do lado de fora todos os agentes por trás dele.

Um script que já começou em um dispositivo continua rodando ali até terminar ou atingir o limite de tempo: o Procy para de
esperar por ele e registra a chamada como cancelada, mas não consegue pará-lo no dispositivo.

## O que fica registrado {#what-is-recorded}

Toda chamada fica no log de auditoria (aplicação `agent.tool`) com o agente (`agent:<name>/<id>`), a ferramenta e a versão dela,
o dispositivo, os argumentos (os sensíveis como `[redacted]`, os longos cortados; para HTTP, o método, o caminho e um hash do
corpo) e o resultado. Uma recusa é registrada uma vez; o mesmo tipo de recusa de novo, da mesma ferramenta no mesmo dispositivo,
é contado, seja o que for que o agente tenha enviado, e a contagem é registrada cerca de um minuto depois. O texto escolhido por um agente (um nome, um valor)
é cortado em 64 caracteres onde quer que o Procy o repita: nas respostas, no log do servidor e no log de auditoria. Uma organização
somente leitura, ou que passou do limite de transferência, também recusa agentes, mas só depois de conferir o token deles. As alterações em
agentes, tokens, ferramentas e no botão geral são registradas com o administrador que as fez; quando um operador da plataforma as faz,
os administradores da organização também são avisados por e-mail, como para o token de API de uma conta de serviço. O que um agente
recebeu de volta é guardado por um dia, para que `procy_call_status` possa responder, e depois esquecido; as chamadas em si são
guardadas por 90 dias (o log de auditoria guarda o próprio registro). As versões da biblioteca que uma ferramenta executa são mantidas quando as versões antigas são
podadas.

## O risco que permanece {#the-risk-that-remains}

Trate um agente como um usuário que pode estar sendo conduzido por qualquer pessoa capaz de colocar um texto na frente dele: uma página web, um e-mail, um chamado ou
a saída de um dispositivo. O Procy limita o que ele pode fazer; não consegue fazê-lo fazer a coisa certa.

- **A saída não é confiável.** O Procy marca o que um dispositivo ou um serviço respondeu como dado não confiável, entre marcadores que o dispositivo
  não consegue forjar, e avisa isso ao agente, mas se um cliente e o modelo dele levam isso em conta depende deles.
- **As ferramentas são tão seguras quanto você as faz.** Um script que executa o que recebe, ou um endpoint de serviço que altera coisas
  via `GET`, dá esse poder ao agente. Publique ferramentas restritas, mantenha a aprovação para cada chamada em tudo o que
  altera um dispositivo e dê aos agentes o menor número de dispositivos que funcione.
- **As aprovações mostram o que roda, não o que isso significa.** Leia os argumentos, e o corpo, antes de aprovar.
- **Tokens são chaves.** Qualquer pessoa com o token de um agente é esse agente. Dê validade aos tokens, guarde-os no cofre de segredos
  do cliente e exclua-os quando terminar.
- **Segredos dentro de outras codificações.** O Procy remove um valor do cofre das respostas nas codificações que conhece (texto puro, URL,
  Base64, JSON); um serviço que o devolva transformado de outra maneira, ou como parte de um valor codificado maior, ainda poderia
  mostrá-lo.
- **Os nomes dos dispositivos chegam ao agente.** Uma ferramenta lista os dispositivos pelo nome (só letras, dígitos, espaços e `. _ : -`; dois
  dispositivos com o mesmo nome recebem os ids entre parênteses), então quem dá nome a um dispositivo pode colocar palavras na frente do agente.
  Uma chamada cita um dispositivo por um rótulo exato que um único dispositivo tem, ou é recusada.
- **Os parâmetros ficam visíveis no dispositivo e no histórico de tarefas**, inclusive os sensíveis, para qualquer pessoa que possa ler os
  processos do dispositivo ou que possa executar comandos no Procy.
