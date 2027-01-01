// Package rejeicoes é o catálogo das rejeições mais comuns da SEFAZ para NF-e (55) e NFC-e (65): o que cada cStat quer dizer,
// como corrigir no Nitrous e se vale tentar de novo sem mudar nada. É uma tabela de dados em Go (sem migration).
//
// Fonte: só oficial. Os códigos e os textos vêm do Manual de Orientação do Contribuinte (MOC) 7.0, Anexo I (Leiaute e Regras
// de Validação da NF-e e da NFC-e, Portal Nacional da NF-e, nfe.fazenda.gov.br), §4.4.2 «Tabela de Códigos de Rejeição»; a causa
// descreve a regra de validação do mesmo Anexo I (a coluna «Regra» é citada em cada linha quando existe) e as Notas Técnicas
// que ela cita. Código cujo texto não conste do MOC não entra: o código desconhecido mostra só a mensagem original da SEFAZ.
package rejeicoes

import "sort"

// Tentar de novo sem mudar nada.
const (
	NaoRepetir = "nao"       // corrija antes: a SEFAZ vai rejeitar igual
	Consultar  = "consultar" // a nota pode já existir na SEFAZ: consulte a situação antes de emitir de novo
	// Repetir: nenhuma linha usa «sim» hoje (as respostas de espera, 108 e 109, são anteriores a 200 e não são rejeição); fica para códigos futuros.
	Repetir = "sim" // a causa passa sozinha (espera): vale tentar de novo
)

// Rejeicao é uma linha do catálogo.
type Rejeicao struct {
	CStat int
	// Causa diz, em português, o que a SEFAZ apontou.
	Causa string
	// Correcao diz o que mexer no Nitrous (tela e campo).
	Correcao string
	// Repetir é NaoRepetir, Consultar ou Repetir.
	Repetir string
	// Fonte cita a seção do MOC (e a regra de validação ou a NT, quando há).
	Fonte string
}

const moc = "MOC 7.0, Anexo I, §4.4.2"

func fonte(regra string) string {
	if regra == "" {
		return moc
	}
	return moc + ", regra " + regra
}

// total monta a rejeição «o total X difere do somatório dos itens» (os totais da nota são calculados pelo Nitrous).
func total(cstat int, o string) Rejeicao {
	return Rejeicao{cstat, "O valor total " + o + " informado na nota não confere com a soma dos itens.",
		"Revise os valores dos itens (desconto, frete, seguro, outras despesas, impostos) e salve a nota novamente para recalcular os totais.", NaoRepetir, fonte("")}
}

const (
	telaLoja       = "Fiscal › Impostos e certificado › Configurações (dados da loja)"
	telaCliente    = "Cadastros › Clientes (cadastro do destinatário)"
	telaProduto    = "Cadastros › Produtos (aba Fiscal)"
	telaCertif     = "Fiscal › Impostos e certificado › Certificado digital"
	telaQR         = "Fiscal › Impostos e certificado › Configurações (ID do token e CSC)"
	telaNatureza   = "Fiscal › Impostos e certificado › Naturezas de operações"
	telaTributacao = "Fiscal › Impostos e certificado › Tributações"
)

var catalogo = []Rejeicao{
	// Autorização, duplicidade e numeração.
	{203, "A SEFAZ não tem este emitente habilitado para emitir NF-e.", "Solicite o credenciamento para emitir NF-e na SEFAZ da UF da loja; depois confira o CNPJ e a IE em " + telaLoja + ".", NaoRepetir, fonte("")},
	{204, "A SEFAZ já tem uma NF-e com o mesmo modelo, série e número deste emitente (não cancelada nem denegada).", "Consulte a situação da nota na SEFAZ antes de emitir novamente: se ela já foi autorizada, o Nitrous atualiza a nota. Não gere outra com o mesmo número.", Consultar, fonte("2B08-20")},
	{206, "A numeração desta nota (série e número) já foi inutilizada na SEFAZ.", "Use um número livre: ajuste a série ou o último número emitido em " + telaLoja + ".", NaoRepetir, fonte("3B08-100")},
	{539, "A SEFAZ já tem esta mesma numeração com outra chave de acesso (outro documento).", "Use a ação Conciliar da nota (o Nitrous não reenvia antes disso, para não duplicar).", NaoRepetir, fonte("2B08-10")},
	{635, "Já há uma nota com o mesmo número e série enviada e ainda em processamento na SEFAZ.", "Aguarde alguns minutos e consulte a situação da nota; só emita novamente se a SEFAZ responder que não a tem.", Consultar, fonte("2B08-50")},
	{252, "O ambiente da nota (produção ou homologação) é diferente do ambiente do serviço da SEFAZ que a recebeu.", "Confira o ambiente da loja em " + telaLoja + " e emita novamente.", NaoRepetir, fonte("B24-10")},
	{244, "A série da NF-e está fora da faixa permitida ao contribuinte (0 a 889 ou 920 a 969).", "Altere a série da loja em " + telaLoja + ".", NaoRepetir, fonte("B26-10 (NT 2018.001)")},

	// Emitente.
	{207, "O CNPJ do emitente (a loja) é inválido: zeros, vazio ou dígito verificador errado.", "Corrija o CNPJ da loja em " + telaLoja + ".", NaoRepetir, fonte("C02-10")},
	{245, "A SEFAZ não encontrou o CNPJ do emitente em seu cadastro.", "Confira o CNPJ da loja em " + telaLoja + "; se estiver correto, o cadastro precisa ser regularizado na SEFAZ da UF.", NaoRepetir, fonte("")},
	{209, "A inscrição estadual (IE) do emitente é inválida para a UF: erro no tamanho, na composição ou no dígito verificador.", "Corrija a IE da loja em " + telaLoja + ".", NaoRepetir, fonte("C17-20 (NT 2018.001)")},
	{229, "A inscrição estadual do emitente não foi informada (vazia ou zeros).", "Informe a IE (ou ISENTO, quando for o caso) em " + telaLoja + ".", NaoRepetir, fonte("C17-10")},
	{230, "A IE do emitente não consta do cadastro de contribuintes da UF.", "Confira a IE da loja em " + telaLoja + "; se estiver correta, o cadastro está irregular na SEFAZ.", NaoRepetir, fonte("1C17-10")},
	{231, "A IE do emitente não está vinculada ao CNPJ informado.", "Confira o CNPJ e a IE da loja em " + telaLoja + ".", NaoRepetir, fonte("1C17-20")},
	{554, "A IE do emitente foi informada como ISENTO, o que a SEFAZ não aceita para este contribuinte.", "Informe o número da inscrição estadual da loja em " + telaLoja + ".", NaoRepetir, fonte("C17-30")},
	{481, "O código de regime tributário (CRT) da loja difere do que está cadastrado na SEFAZ.", "Corrija o regime tributário da loja em " + telaLoja + " conforme o cadastro da SEFAZ.", NaoRepetir, fonte("7C21-10, opcional por UF, NT 2022.003")},
	{936, "A razão social do emitente difere da que está no cadastro da SEFAZ (o MOC também usa o código 936 para o vínculo do emitente com o PAA).", "Corrija a razão social da loja em " + telaLoja + ", igual à do cadastro da SEFAZ.", NaoRepetir, fonte("")},
	{240, "A SEFAZ apontou irregularidade fiscal do emitente.", "Regularize a situação do CNPJ junto à SEFAZ da UF; não depende de ajuste na nota.", NaoRepetir, fonte("")},
	{781, "O emitente não está habilitado a emitir NFC-e na SEFAZ.", "Solicite a habilitação para NFC-e na SEFAZ da UF (e cadastre o CSC em " + telaQR + ").", NaoRepetir, fonte("1C17-38")},

	// Certificado digital e assinatura.
	{213, "O CNPJ base do emitente é diferente do CNPJ base do certificado digital usado na assinatura.", "Envie o certificado A1 do CNPJ da loja em " + telaCertif + ".", NaoRepetir, fonte("F03 (NT 2018.001)")},
	{227, "O CPF do emitente é diferente do CPF do certificado digital.", "Envie o certificado A1 do titular da loja em " + telaCertif + ".", NaoRepetir, fonte("F03A (NT 2018.001)")},
	{280, "O certificado de transmissão é inválido: ausente, versão diferente de 3, certificado de AC ou sem uso de «Autenticação Cliente».", "Envie um certificado A1 válido (e-CNPJ ICP-Brasil) em " + telaCertif + ".", NaoRepetir, fonte("A01")},
	{281, "O certificado digital está fora do prazo de validade.", "Renove o certificado e envie o novo A1 em " + telaCertif + ".", NaoRepetir, fonte("A02")},
	{283, "A cadeia de certificação do certificado tem erro (AC emissora não cadastrada na SEFAZ, revogada ou que não assinou o certificado).", "Envie o certificado A1 completo, emitido por uma AC ICP-Brasil, em " + telaCertif + ".", NaoRepetir, fonte("A03")},
	{284, "O certificado digital foi revogado.", "Obtenha um novo certificado com a certificadora e envie-o em " + telaCertif + ".", NaoRepetir, fonte("A05")},

	// Prazos e datas.
	{228, "A data de emissão é muito antiga: excede 30 dias (ou o limite definido pela SEFAZ da UF).", "Edite a nota e informe a data de emissão atual.", NaoRepetir, fonte("B09-20 (NT 2012.003)")},
	{703, "A data e hora de emissão são posteriores ao horário em que a SEFAZ recebeu a nota (a tolerância é de 5 minutos).", "Edite a nota e use uma data de emissão que não seja futura; confira também o relógio do computador.", NaoRepetir, fonte("B09-10")},
	{704, "A NFC-e foi recebida com mais de 5 minutos de atraso em relação à data e hora de emissão.", "Não repita o mesmo envio: edite a nota para usar a data e hora atuais e emita; sem conexão com a internet, emita em contingência (Contingências, na lista de NFC-e).", NaoRepetir, fonte("B09-40")},
	{506, "A data de saída é anterior à data de emissão.", "Edite a nota e ajuste a data de saída para igual ou posterior à emissão.", NaoRepetir, fonte("")},

	// Destinatário.
	{208, "O CNPJ do destinatário é inválido: zeros ou dígito verificador errado.", "Corrija o CNPJ no " + telaCliente + " e na nota.", NaoRepetir, fonte("E02-10")},
	{246, "A SEFAZ não encontrou o CNPJ do destinatário em seu cadastro.", "Confira o CNPJ no " + telaCliente + ".", NaoRepetir, fonte("")},
	{490, "Um CPF informado na nota (destinatário, por exemplo) é inválido: zeros ou dígito verificador errado.", "Corrija o CPF no " + telaCliente + " e na nota.", NaoRepetir, fonte("")},
	{210, "A IE do destinatário é inválida para a UF: erro no tamanho, na composição ou no dígito verificador.", "Corrija a IE no " + telaCliente + " (ou marque o cliente como não contribuinte/isento).", NaoRepetir, fonte("E17-50")},
	{232, "A IE do destinatário não foi informada, e a nota o trata como contribuinte.", "Informe a IE no " + telaCliente + ", ou marque o cliente como isento ou não contribuinte.", NaoRepetir, fonte("")},
	{233, "A IE do destinatário não consta do cadastro de contribuintes da UF dele.", "Confira a IE no " + telaCliente + ".", NaoRepetir, fonte("5E17-10 (NT 2019.001)")},
	{234, "A IE do destinatário não está vinculada ao CNPJ dele.", "Confira o CNPJ e a IE no " + telaCliente + ".", NaoRepetir, fonte("5E17-20 (NT 2019.001)")},
	{220, "O destinatário tem o mesmo CNPJ ou CPF do emitente.", "Altere o destinatário da nota (a loja não pode ser o próprio destinatário).", NaoRepetir, fonte("E02-20")},
	{696, "Destinatário não contribuinte (indicador 9) numa saída que não é com consumidor final.", "Marque a operação como venda a consumidor final ou corrija o indicador de IE do cliente em " + telaCliente + ".", NaoRepetir, fonte("E16a-40 (NT 2019.001)")},
	{529, "Operação com destinatário isento de IE com CST 50 (suspensão) ou 51 (diferimento) do ICMS.", "Altere o CST do ICMS do item no grupo de tributação da natureza em " + telaNatureza + ".", NaoRepetir, fonte("N12-80")},

	// Produto: NCM, CFOP, GTIN, CEST.
	{777, "O NCM do item não tem as 8 posições.", "Informe o NCM completo (8 dígitos) em " + telaProduto + ".", NaoRepetir, fonte("I05-10 (NT 2013/005)")},
	{778, "O NCM do item não existe na tabela de NCM publicada pelo MDIC.", "Corrija o NCM em " + telaProduto + ".", NaoRepetir, fonte("I05-20")},
	{471, "O NCM «00» foi usado em item que não é serviço nem nota de ajuste.", "Informe o NCM real do produto em " + telaProduto + ".", NaoRepetir, fonte("I05-24 (NT 2014/004)")},
	{770, "O CFOP do item não existe ou não pode ser usado em NF-e, conforme a tabela de apoio do Portal da NF-e.", "Corrija o CFOP na " + telaNatureza + " ou no item da nota.", NaoRepetir, fonte("I08-04 (NT 2015.002)")},
	{518, "CFOP de entrada (inicia por 1, 2 ou 3) numa NF-e de saída.", "Use um CFOP de saída (5, 6 ou 7) ou corrija o tipo da nota, na " + telaNatureza + ".", NaoRepetir, fonte("I08-10")},
	{519, "CFOP de saída (inicia por 5, 6 ou 7) numa NF-e de entrada.", "Use um CFOP de entrada (1, 2 ou 3) ou corrija o tipo da nota, na " + telaNatureza + ".", NaoRepetir, fonte("I08-20")},
	{725, "A NFC-e tem item com CFOP que ela não aceita (só os CFOP de venda a consumidor final previstos, como 5.101, 5.102 e 5.103).", "Altere a natureza de operação do item para uma de venda ao consumidor em " + telaNatureza + ".", NaoRepetir, fonte("I08-150")},
	{731, "CFOP de operação com o exterior (inicia por 3 ou 7), mas a nota não está marcada como operação com o exterior.", "Ajuste o destino da operação e o CFOP na nota (" + telaNatureza + ").", NaoRepetir, fonte("I08-30")},
	{732, "CFOP de operação interestadual (inicia por 2 ou 6), mas o destino da nota não está marcado como interestadual.", "Confira a UF do cliente em " + telaCliente + " e a natureza de operação da nota.", NaoRepetir, fonte("I08-40")},
	{733, "CFOP de operação interna (inicia por 1 ou 5), mas o destino da nota não está marcado como interno.", "Confira a UF do cliente em " + telaCliente + " e a natureza de operação da nota.", NaoRepetir, fonte("I08-50")},
	{772, "Operação interestadual com a UF do destinatário igual à UF do emitente.", "Corrija a UF do endereço do cliente em " + telaCliente + " ou use uma natureza de operação interna.", NaoRepetir, fonte("E12-30")},
	{773, "Operação interna com a UF do destinatário diferente da UF do emitente.", "Corrija a UF do endereço do cliente em " + telaCliente + " ou use uma natureza de operação interestadual.", NaoRepetir, fonte("E12-40 (NT 2015.003)")},
	{611, "O código de barras (GTIN, cEAN) do item tem dígito de controle inválido.", "Corrija o GTIN em " + telaProduto + ", ou informe «SEM GTIN» se o produto não tiver.", NaoRepetir, fonte("I03-10")},
	{612, "O GTIN da unidade tributável (cEANTrib) do item tem dígito de controle inválido.", "Corrija o GTIN em " + telaProduto + ", ou informe «SEM GTIN» se o produto não tiver.", NaoRepetir, fonte("I12-10")},
	{806, "Item com ICMS-ST (CST 10, 30, 60, 70 ou 90 / CSOSN equivalente) sem o CEST.", "Informe o CEST em " + telaProduto + ".", NaoRepetir, fonte("N23-10 (NT 2015.003)")},
	{483, "O desconto do item é maior que o valor do produto.", "Edite o item e reduza o desconto.", NaoRepetir, fonte("I17-10 (NT 2015.002)")},
	{629, "O valor do produto não é igual a quantidade comercial × valor unitário de comercialização.", "Corrija quantidade, valor unitário ou o valor do item na nota.", NaoRepetir, fonte("")},
	{630, "O valor do produto não é igual a quantidade tributável × valor unitário de tributação.", "Corrija quantidade e valor unitário tributáveis do item na nota.", NaoRepetir, fonte("")},

	// Tributação.
	{528, "O valor do ICMS do item não confere com base de cálculo × alíquota.", "Revise a tributação do item (base e alíquota) no grupo de tributação da " + telaTributacao + " e salve a nota novamente.", NaoRepetir, fonte("")},
	{590, "Informado CST do ICMS numa loja do Simples Nacional (CRT = 1 ou 4, MEI), que usa CSOSN.", "Confira o regime em " + telaLoja + " e o grupo de tributação da " + telaTributacao + " (CSOSN para o Simples).", NaoRepetir, fonte("")},
	{591, "Informado CSOSN numa loja que não é do Simples Nacional (CRT diferente de 1), que usa CST.", "Confira o regime em " + telaLoja + " e o grupo de tributação da " + telaTributacao + " (CST fora do Simples).", NaoRepetir, fonte("")},
	{745, "A NF-e tem item sem o grupo de tributação do PIS.", "Informe o CST do PIS no grupo de tributação da " + telaTributacao + ".", NaoRepetir, fonte("Q01-20")},
	{748, "A NF-e tem item sem o grupo de tributação da COFINS.", "Informe o CST da COFINS no grupo de tributação da " + telaTributacao + ".", NaoRepetir, fonte("S01-20")},

	// Totais.
	total(531, "da base de cálculo do ICMS"),
	total(532, "do ICMS"),
	total(533, "da base de cálculo do ICMS-ST"),
	total(534, "do ICMS-ST"),
	total(535, "do frete"),
	total(536, "do seguro"),
	total(537, "do desconto"),
	total(538, "do IPI"),
	total(564, "dos produtos/serviços"),
	{610, "O valor total da nota não confere com a soma dos valores que o compõem (produtos, frete, seguro, outras despesas, impostos, menos descontos).", "Revise os valores da nota e salve novamente para recalcular o total.", NaoRepetir, fonte("")},

	// Referências e devolução.
	{267, "Uma chave de acesso referenciada na nota não existe na SEFAZ.", "Corrija a chave da nota referenciada (ou use a nota de devolução gerada pelo Nitrous a partir da venda ou compra).", NaoRepetir, fonte("3BA02-10")},
	{321, "A NF-e de devolução de mercadoria não tem documento fiscal referenciado.", "Informe a chave da nota original (NF-e referenciada) na nota de devolução.", NaoRepetir, fonte("")},
	{327, "A nota tem finalidade de devolução de mercadoria, mas um CFOP de item não é válido para essa finalidade.", "Use a natureza de operação de devolução, com CFOP de devolução, em " + telaNatureza + ".", NaoRepetir, fonte("")},
	{328, "CFOP de devolução de mercadoria em nota que não tem finalidade de devolução.", "Marque a finalidade «Devolução de mercadoria» na nota ou altere o CFOP.", NaoRepetir, fonte("")},

	// NFC-e e QR Code.
	{394, "A NFC-e foi enviada sem o QR Code.", "Confira o ID do token e o CSC (ou a versão do QR Code) em " + telaQR + " e emita novamente.", NaoRepetir, fonte("ZX02-10")},
	{395, "O endereço de consulta do QR Code é diferente do que a SEFAZ da UF definiu.", "Confira a UF da loja em " + telaLoja + " e o ambiente; se persistir, avise o suporte do Nitrous.", NaoRepetir, fonte("ZX02-20")},
	{462, "O identificador do CSC usado no QR Code não está cadastrado na SEFAZ.", "Corrija o ID do token em " + telaQR + " (o mesmo do portal da SEFAZ, no ambiente certo).", NaoRepetir, fonte("ZX02-104 (NT 2016.002)")},
	{463, "O identificador do CSC usado no QR Code foi revogado pela empresa antes da data de emissão.", "Gere um novo CSC no portal da SEFAZ e informe o ID e o código em " + telaQR + ".", NaoRepetir, fonte("ZX02-108 (NT 2016.002)")},
	{464, "O hash do QR Code não confere com o calculado pela SEFAZ (em geral, CSC incorreto).", "Confira o CSC (e o ID do token) do ambiente em " + telaQR + ".", NaoRepetir, fonte("ZX02-120 (NT 2016.002)")},
	{706, "NFC-e emitida para operação de entrada.", "A NFC-e é válida apenas para venda: use a NF-e (55) para esta operação.", NaoRepetir, fonte("B11-10")},
	{707, "NFC-e para operação interestadual ou com o exterior.", "A NFC-e é válida apenas dentro da UF da loja: use a NF-e (55) para esta operação.", NaoRepetir, fonte("B11a-10")},
	{780, "O total da NFC-e excede o limite definido pela SEFAZ (padrão do MOC: R$ 200.000,00, ajustável por UF).", "Confira o valor da venda: acima do limite da UF a NFC-e não é aceita.", NaoRepetir, fonte("W16-30")},
	{373, "Na NFC-e em homologação, a descrição do primeiro item deve ser «NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL».", "Confira o ambiente da loja em " + telaLoja + ": em produção a nota não usa esse texto.", NaoRepetir, fonte("I04-10 (NT 2015.002)")},

	// Leiaute e XML.
	{215, "O XML enviado não obedece ao leiaute (schema) da NF-e.", "Leia o texto original da SEFAZ, que indica a tag com erro, e corrija o campo correspondente na nota. Se o campo parecer certo, avise o suporte do Nitrous.", NaoRepetir, fonte("D01")},
	{243, "O XML enviado está mal formado (não é um XML válido).", "Emita novamente; se persistir, avise o suporte do Nitrous.", NaoRepetir, fonte("")},
}

// campos liga o código ao campo da nota que corrige a rejeição, no caminho dos erros de validação («itens[].» = no item recusado).
// Só entra o código cuja causa e correção, no catálogo acima, apontam um único campo do formulário. Fora daqui: correção na loja, no
// certificado ou no grupo de tributação; duas correções possíveis (CFOP × UF do destinatário, natureza × cadastro); e o GTIN, que a
// nota não edita (vem do produto).
var campos = map[int]string{
	208: "destinatario.documento", 220: "destinatario.documento", 246: "destinatario.documento",
	210: "destinatario.ie", 232: "destinatario.ie", 233: "destinatario.ie", 234: "destinatario.ie",
	228: "emissao", 703: "emissao", 704: "emissao",
	506: "data_saida",
	267: "nfe_referenciadas", 321: "nfe_referenciadas",
	471: "itens[].ncm", 777: "itens[].ncm", 778: "itens[].ncm",
	806: "itens[].cest",
	327: "itens[].cfop", 518: "itens[].cfop", 519: "itens[].cfop", 725: "itens[].cfop", 770: "itens[].cfop",
	483: "itens[].desconto",
}

// Campo devolve o campo da nota apontado pelo cStat, ou vazio quando a correção não está num único campo dela.
func Campo(cstat int) string { return campos[cstat] }

var porCodigo = func() map[int]Rejeicao {
	m := make(map[int]Rejeicao, len(catalogo))
	for _, r := range catalogo {
		m[r.CStat] = r
	}
	return m
}()

// Buscar devolve a explicação do cStat, ou false quando o código não está no catálogo (a tela então mostra só o texto original).
func Buscar(cstat int) (Rejeicao, bool) {
	r, ok := porCodigo[cstat]
	return r, ok
}

// Todas devolve o catálogo inteiro, ordenado por cStat (cópia).
func Todas() []Rejeicao {
	out := append([]Rejeicao(nil), catalogo...)
	sort.Slice(out, func(i, j int) bool { return out[i].CStat < out[j].CStat })
	return out
}
