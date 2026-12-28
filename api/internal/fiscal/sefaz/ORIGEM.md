# Endereços conferidos em 11/11/2026 (X-08a)

Consulta documental, sem requisições aos webservices fiscais.

- NF-e BA, seis serviços 4.00: [Portal Nacional, homologação](https://hom.nfe.fazenda.gov.br/PORTAL/WebServices.aspx?AspxAutoDetectCookieSupport=1). Host `hnfe.sefaz.ba.gov.br`, caminhos explícitos em `urls.json`: autorização, retorno, consulta protocolo, status, recepção de evento (110111 e 110110) e inutilização. Conferidos sem alteração.
- NFC-e BA: [SEFAZ-BA, documentos fiscais/NFC-e](https://www.sefaz.ba.gov.br/inspetoria-eletronica/icms/documentos-fiscais/nota-fiscal-de-consumidor-eletronica/?highlight=nfce) e [SVRS, serviços](https://dfe-portal.svrs.rs.gov.br/NFCE/Servicos). A BA usa SVRS; seis serviços em `nfce-homologacao.svrs.rs.gov.br`, inclusive cancelamento 110111. NFC-e não admite CC-e.
- Ambiente Nacional: [Portal Nacional, homologação](https://hom.nfe.fazenda.gov.br/portal/WebServices.aspx?AspxAutoDetectCookieSupport=1) e [produção](https://www.nfe.fazenda.gov.br/PORTAL/webServices.aspx?AspxAutoDetectCookieSupport=1&tipoConteudo=OUC%2FYVNWZfo%3D). Homologação publica `hom1.nfe.fazenda.gov.br` para distribuição e manifestação (210200, 210210, 210220, 210240); produção usa `www1` para distribuição e `www` para manifestação. Recepção usa `NFeRecepcaoEvento4/NFeRecepcaoEvento4.asmx`, namespace `NFeRecepcaoEvento4`, sem o cabeçalho legado.

O fetch direto do Portal teve loop de redirecionamento; os catálogos foram conferidos no conteúdo indexado da fonte oficial. A página estadual de SP ainda mostra `hom.nfe` para AN; adotamos o host do próprio Portal Nacional. Disponibilidade, mTLS e credenciamento continuam dependendo da homologação real X-08.

## Consulta Cadastro (X-23, 25/11/2026)

A [SEFAZ-BA](https://www.sefaz.ba.gov.br/inspetoria-eletronica/icms/documentos-fiscais/nota-fiscal-eletronica/)
e a [SVRS](https://dfe-portal.svrs.rs.gov.br/Nfe/Servicos) publicam `CadConsultaCadastro4` para a BA
em produção e homologação. A SVRS também lista GO, MS, MT, PE, PR, RS, SP e o próprio serviço virtual.
O Portal Nacional complementa os endereços de AM, MG e a homologação de RS e SVRS. A lista nacional
associa AC, ES, RN, PB e SC à SVRS especificamente para Consulta Cadastro.
[Produção](https://www.nfe.fazenda.gov.br/portal/WebServices.aspx?AspxAutoDetectCookieSupport=1)
· [Homologação](https://hom.nfe.fazenda.gov.br/portal/WebServices.aspx?AspxAutoDetectCookieSupport=1).

O método SOAP é `consultaCadastro`, conforme a
[NT 2016.002, §§ 2.3–2.4](https://www.nfe.fazenda.gov.br/portal/exibirArquivo.aspx?conteudo=mqf2EDdt9Ug%3D).
O leiaute da mensagem permanece em 2.00. Os códigos de resposta e a situação cadastral seguem o
[MOC 7.0, § 5.6](https://www.nfe.fazenda.gov.br/portal/exibirArquivo.aspx?conteudo=LrBx7WT9PuA%3D).

## Eventos de vínculo de pagamento (X-37, 01/12/2026)

Consulta documental, sem requisições aos webservices fiscais. O evento 110300 (vincular a transação de pagamento a uma nota autorizada) e o
110001 (cancelamento de evento) seguem a [NT 2026.006 v1.01, §4 e §5](https://dfe-portal.svrs.rs.gov.br/NFE/DownloadArquivoEstatico/?sistema=NFE&tipoArquivo=3&nomeArquivo=NT_2026.006_v1.01_RTC_VinculacaoPagamento.pdf)
e a [NT 2025.002 v1.53, §8.13](https://dfe-portal.svrs.rs.gov.br/NFE/DownloadArquivoEstatico/?sistema=NFE&tipoArquivo=3&nomeArquivo=NT_2025.002_v1.53_RTC_NF-e_IBS_CBS_IS.pdf).
Os dois usam a recepção de evento já cadastrada (`NFeRecepcaoEvento4`, serviço «Evento»), sem endereço novo. Os XSD `e110300_v1.00.xsd` e
`e110001_v1.00.xsd` vêm do Pacote de Liberação 010h v1.03 (`PL_010h_v1.03/Evento/`, o mesmo conteúdo do 010g); a lista de SHA-256 está em
`schemas/ORIGEM.md`.
