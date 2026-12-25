---
title: Procy
draft: false
source_hash: 40a664ca5bad42d86650a2490fe423f79187cfe8dfc335f6a84bc463ed239e2b
---

![Procy: o guaxinim esperto que passa um túnel seguro por baixo de um firewall até um servidor](/docs/images/procy-hero.svg)

O Procy oferece acesso remoto e gerenciamento dos seus servidores, roteadores e estações de trabalho, sem VPN, sem jump hosts
e sem redirecionamento de portas. Um pequeno cliente (`rport`) em cada dispositivo se conecta ao servidor Procy (`rportd`) e mantém
a conexão aberta. Por ela você vê toda a sua frota, executa comandos e scripts, agenda tarefas, abre túneis SSH, de área de trabalho remota
e web direto do navegador e guarda segredos compartilhados em um cofre.

![Como o Procy funciona: administradores e usuários acessam o servidor Procy por HTTPS; os clientes em redes privadas se conectam a ele através do firewall, e os túneis passam por essa conexão](/docs/images/procy-principle.svg)

Toda conexão começa do lado do dispositivo. Nada na rede do dispositivo precisa aceitar conexões de entrada.
As pessoas acessam os dispositivos com o login no Procy, pelo site ou pelo comando [`procy`](/docs/api-and-cli/cli/),
sem abrir nenhuma porta na internet. Os túneis também podem ligar dois dispositivos diretamente, por exemplo os
terminais de um depósito e o servidor do ERP em outro local.

**Novidades de dezembro de 2026:** conexões pelo seu login por padrão, uma configuração de portas públicas por organização,
túneis entre dispositivos e um único programa `procy` para todos os sistemas. Veja as [Novidades](/docs/whats-new/).

## Escolha o seu caminho {#choose-your-path}

**Procy hospedado.** Nós operamos o servidor para você em [procy.sh](https://procy.sh). Cadastre-se com Google ou Microsoft, ganhe um teste grátis,
convide sua equipe e adicione dispositivos em poucos minutos.
{{< button relref="/hosted/getting-started" >}}Comece no procy.sh{{< /button >}}

**Auto-hospedado.** Execute o mesmo servidor de código aberto na sua própria máquina, com SQLite ou Postgres, e em vários nós se
precisar.
{{< button relref="/self-hosting/quick-start" >}}Início rápido da auto-hospedagem{{< /button >}}

Os dois usam o mesmo software. A maioria das páginas vale para ambos. As páginas e seções que valem só para um deles avisam isso
logo no início.

## O que há nesta documentação {#whats-in-these-docs}

| Seção | O que ela aborda |
| --- | --- |
| [Procy hospedado](/docs/hosted/) | Cadastro, organizações, membros, permissões, faturamento e as regras de firewall do procy.sh. |
| [Dispositivos](/docs/devices/) | Instalação e pareamento do cliente, quem pode acessar um dispositivo, grupos de dispositivos, tags e rótulos, status de atualização e monitoramento. |
| [Túneis e acesso remoto](/docs/remote-access/) | Túneis SSH, RDP, VNC e web, sob demanda ou permanentes, e os proxies do navegador. |
| [Comandos e automação](/docs/automation/) | Comandos, scripts e a biblioteca de scripts, agendamentos, envio de arquivos e o cofre. |
| [API e CLI](/docs/api-and-cli/) | Tokens de API e autenticação, a API REST e a linha de comando `procy`. |
| [Auto-hospedagem](/docs/self-hosting/) | Instalar, proteger e escalar o seu próprio servidor: HTTPS, Postgres, login com Google ou Microsoft, 2FA. |

A API REST está descrita na [referência da API](/docs/api/).

{{< hint type=note >}}
Os programas, pacotes e arquivos de configuração ainda usam os nomes `rport`: `rportd` (servidor), `rport` (cliente),
`/etc/rport/rportd.conf` e `/etc/rport/rport.conf`.
{{< /hint >}}

## Ajuda e feedback {#help-and-feedback}

- **Bugs e pedidos de recursos:** [abra uma issue](https://github.com/pohcee/procy-server/issues) no GitHub.
- **Perguntas e conversa:** entre no [Discord do Procy](https://discord.gg/uyTU7WkCrx).
- **Suporte ao Procy hospedado:** [support@procy.sh](mailto:support@procy.sh).
- **Relatórios de segurança:** [security@procy.sh](mailto:security@procy.sh). Por favor, não abra uma issue pública.

## Por que Procy? {#why-procy}

Todo projeto precisa de um mascote, e o nosso é um guaxinim: habilidoso com as mãos, ativo à noite e muito bom em entrar em
lugares onde nunca deveria chegar. É exatamente o trabalho de um túnel remoto.

O primeiro nome cogitado foi **Cannie**. Em inglês ele soa como *canny* (astuto), que é exatamente o que um guaxinim é, e também
como *can*, a lata de lixo que todo guaxinim sabe abrir. Infelizmente, metade da internet teve a mesma ideia.

Então recorremos ao latim. O gênero do guaxinim é *Procyon*, e *callidus* significa esperto ou habilidoso: ***Procyon callidus***,
o guaxinim esperto. De quebra, Procyon também é a estrela mais brilhante de *Canis Minor*, então um pouco de Cannie continua vivo no
céu noturno.

*Procyon callidus* é comprido demais, e assim virou **Procy** (pronuncia-se "PRÔ-si"). Soa bem parecido com *proxy*, o que, para uma
ferramenta de túneis e acesso remoto, decidimos que é um recurso, não um bug.

## Licença e créditos {#license-and-credits}

O Procy é código aberto sob a [GNU Affero General Public License v3.0](https://github.com/pohcee/procy-server/blob/main/LICENSE)
(AGPL-3.0-only). Se você executar uma versão modificada como serviço de rede, precisa oferecer o código-fonte dela aos
usuários desse serviço.

O Procy dá continuidade aos projetos de código aberto rport e OpenRPort. O código deles foi publicado sob a Licença MIT e está
incluído nos termos originais. O aviso está em
[LICENSES/MIT-rport-openrport.txt](https://github.com/pohcee/procy-server/blob/main/LICENSES/MIT-rport-openrport.txt),
e o arquivo [NOTICE](https://github.com/pohcee/procy-server/blob/main/NOTICE) traz os detalhes. Agradecemos ao
[jpillora/chisel](https://github.com/jpillora/chisel) pela base dos túneis.
