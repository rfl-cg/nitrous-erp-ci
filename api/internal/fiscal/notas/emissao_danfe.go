package notas

import (
	"context"
	"fmt"
	"html"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/linkpublico"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	pmail "nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- DANFE ----------
//
// O DANFE é gerado pelo Nitrous a partir dos dados gravados da nota (e do QR Code do XML autorizado, na NFC-e).
// Os mesmos dados alimentam a impressão HTML e o PDF gerado no servidor.

type DanfeParte struct {
	Nome      string `json:"nome"`
	Fantasia  string `json:"fantasia"`
	Documento string `json:"documento"`
	IE        string `json:"ie"`
	Endereco  string `json:"endereco" doc:"Logradouro, número e complemento"`
	Bairro    string `json:"bairro"`
	Municipio string `json:"municipio"`
	UF        string `json:"uf"`
	CEP       string `json:"cep"`
	Telefone  string `json:"telefone"`
	Email     string `json:"email"`
}

type DanfeItem struct {
	RTC          *DanfeRTCItem `json:"rtc,omitempty"`
	Ordem        int           `json:"ordem"`
	Codigo       string        `json:"codigo"`
	Descricao    string        `json:"descricao"`
	NCM          string        `json:"ncm"`
	CST          string        `json:"cst" doc:"Origem + CST (regime normal) ou CSOSN (Simples Nacional)"`
	CFOP         string        `json:"cfop"`
	Unidade      string        `json:"unidade"`
	Quantidade   string        `json:"quantidade"`
	ValorUnit    string        `json:"valor_unit"`
	Desconto     string        `json:"desconto"`
	ValorTotal   string        `json:"valor_total"`
	BaseICMS     string        `json:"base_icms"`
	ValorICMS    string        `json:"valor_icms"`
	ValorIPI     string        `json:"valor_ipi"`
	AliquotaICMS string        `json:"aliquota_icms"`
	AliquotaIPI  string        `json:"aliquota_ipi"`
}

type DanfePagamento struct {
	Forma string `json:"forma"`
	Valor string `json:"valor"`
	Troco string `json:"troco"`
}

type DanfeTransporte struct {
	Modalidade  string `json:"modalidade"`
	Nome        string `json:"nome"`
	Documento   string `json:"documento"`
	IE          string `json:"ie"`
	Endereco    string `json:"endereco"`
	Municipio   string `json:"municipio"`
	UF          string `json:"uf"`
	Quantidade  string `json:"quantidade"`
	Especie     string `json:"especie"`
	PesoBruto   string `json:"peso_bruto"`
	PesoLiquido string `json:"peso_liquido"`
	// Caixas do DANFE oficial (MOC 7.0 Anexo II, X29 e X30); só quando a nota informa e o XML dela tem o grupo vol
	Marca     string `json:"marca,omitempty" doc:"Marca dos volumes"`
	Numeracao string `json:"numeracao,omitempty" doc:"Numeração dos volumes"`
	// nota-55: só quando a nota informa; sem eles o DANFE sai como antes
	Veiculo  string `json:"veiculo,omitempty" doc:"Placa, UF e RNTC do veículo"`
	Reboques string `json:"reboques,omitempty" doc:"Placa, UF e RNTC de cada reboque"`
}

// veiculoDoDanfe escreve «ABC1D23 / BA · RNTC 123».
func veiculoDoDanfe(v fiscal.VeiculoNFe) string {
	s := v.Placa + " / " + v.UF
	if v.RNTC != "" {
		s += " · RNTC " + v.RNTC
	}
	return s
}

type Danfe struct {
	RTC              *DanfeRTCTotais  `json:"rtc,omitempty"`
	Logo             string           `json:"logo"`
	Modelo           int              `json:"modelo" enum:"55,65"`
	Serie            int              `json:"serie"`
	Numero           int64            `json:"numero"`
	Status           string           `json:"status"`
	Ambiente         int              `json:"ambiente"`
	Simulado         bool             `json:"simulado"`
	Chave            string           `json:"chave"`
	ChaveFormatada   string           `json:"chave_formatada" doc:"Chave de acesso em grupos de quatro dígitos"`
	Protocolo        string           `json:"protocolo"`
	AutorizadaEm     *time.Time       `json:"autorizada_em"`
	Emissao          time.Time        `json:"emissao"`
	DataSaida        *time.Time       `json:"data_saida"`
	TipoOperacao     int              `json:"tipo_operacao"`
	Natureza         string           `json:"natureza"`
	Emitente         DanfeParte       `json:"emitente"`
	Destinatario     *DanfeParte      `json:"destinatario"`
	Itens            []DanfeItem      `json:"itens"`
	Totais           NotaTotais       `json:"totais"`
	Transporte       DanfeTransporte  `json:"transporte"`
	Pagamentos       []DanfePagamento `json:"pagamentos"`
	InfoComplementar string           `json:"info_complementar" doc:"Texto do DANFE: informações complementares e tributos aproximados"`
	InfoFisco        string           `json:"info_fisco"`
	QRCode           string           `json:"qrcode" doc:"NFC-e: endereço do QR Code do XML autorizado"`
	URLConsulta      string           `json:"url_consulta"`
	Aviso            string           `json:"aviso" doc:"Faixa de alerta do documento (sem valor fiscal, cancelada…)"`
	Referenciadas    []string         `json:"referenciadas"`
	Cartas           []EventoNota     `json:"cartas"`
	Garantia         []DanfeGarantia  `json:"garantia,omitempty" required:"false" doc:"Garantia dada pela loja nos produtos da venda; não está no XML, por isso é impresso em um bloco separado do DANFE"`
	Vias             int              `json:"vias" doc:"Vias do DANFE NFC-e: 2 (consumidor e estabelecimento, sempre completo) em contingência offline na Bahia (RICMS-BA, art. 107-G, I); 1 nos demais casos"`
	Via              string           `json:"-"`
	Precisao         num.Precisao     `json:"-"`
}

var (
	reQR     = regexp.MustCompile(`(?s)<qrCode>(.*?)</qrCode>`)
	reURLCh  = regexp.MustCompile(`(?s)<urlChave>(.*?)</urlChave>`)
	reCDATA  = regexp.MustCompile(`(?s)^<!\[CDATA\[(.*)\]\]>$`)
	nomeMeio = map[string]string{"01": "Dinheiro", "02": "Cheque", "03": "Cartão de crédito", "04": "Cartão de débito", "05": "Crédito loja", "10": "Vale alimentação", "11": "Vale refeição",
		"12": "Vale presente", "13": "Vale combustível", "14": "Duplicata mercantil", "15": "Boleto bancário", "16": "Depósito bancário", "17": "Pix", "18": "Transferência", "19": "Fidelidade", "90": "Sem pagamento", "91": "Pagamento posterior", "99": "Outros"}
	nomeFrete = map[int]string{0: "Por conta do remetente (CIF)", 1: "Por conta do destinatário (FOB)", 2: "Por conta de terceiros", 3: "Próprio, por conta do remetente", 4: "Próprio, por conta do destinatário", 9: "Sem frete"}
)

func textoXML(re *regexp.Regexp, xml string) string {
	m := re.FindStringSubmatch(xml)
	if m == nil {
		return ""
	}
	v := strings.TrimSpace(m[1])
	if c := reCDATA.FindStringSubmatch(v); c != nil {
		return c[1]
	}
	return html.UnescapeString(v)
}

func agrupaChave(c string) string {
	var p []string
	for i := 0; i < len(c); i += 4 {
		f := i + 4
		if f > len(c) {
			f = len(c)
		}
		p = append(p, c[i:f])
	}
	return strings.Join(p, " ")
}

// enderecoDanfe é a linha «logradouro, número - complemento» das partes do DANFE.
func enderecoDanfe(logradouro, numero, complemento string) string {
	end := strings.TrimSpace(logradouro + ", " + numero)
	if complemento != "" {
		end += " - " + complemento
	}
	return end
}

func parteLoja(c FiscalConfig) DanfeParte {
	end := enderecoDanfe(c.Logradouro, c.Numero, c.Complemento)
	return DanfeParte{Nome: c.RazaoSocial, Fantasia: c.Fantasia, Documento: c.CNPJ, IE: c.IE, Endereco: end, Bairro: c.Bairro, Municipio: c.Cidade, UF: c.UF, CEP: c.CEP, Telefone: c.Telefone, Email: c.Email}
}

// xmlDaNota lê o XML da nota para o DANFE. Nota sem XML (ainda não autorizada) ou sem linha devolve texto vazio, como sempre;
// erro de banco volta ao chamador em vez de gerar um DANFE sem os dados do XML (ROB-51).
func xmlDaNota(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var x *string
	if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT xml FROM notas_fiscais WHERE id = $1`, id), &x); err != nil {
		return "", err
	}
	if x == nil {
		return "", nil
	}
	return *x, nil
}

// dadosDanfe copia da nota o que o DANFE imprime, menos o que vem da loja: serve à nota emitida e à do fornecedor (lida do XML).
func dadosDanfe(n NotaFiscal) Danfe {
	d := Danfe{Modelo: n.Modelo, Serie: n.Serie, Numero: n.Numero, Status: n.Status, Ambiente: n.Ambiente, Simulado: n.Simulado, Chave: n.Chave, ChaveFormatada: agrupaChave(n.Chave),
		Protocolo: n.Protocolo, AutorizadaEm: n.AutorizadaEm, Emissao: n.Emissao, DataSaida: n.DataSaida, TipoOperacao: n.TipoOperacao, Natureza: n.NaturezaNome,
		Totais: n.Totais, InfoFisco: n.InfoFisco, Itens: []DanfeItem{}, Pagamentos: []DanfePagamento{}, Referenciadas: n.NFeReferenciadas, Cartas: []EventoNota{}}
	if dest := n.Destinatario; dest != nil {
		end := enderecoDanfe(dest.Logradouro, dest.Numero, dest.Complemento)
		d.Destinatario = &DanfeParte{Nome: dest.Nome, Documento: dest.Documento, IE: dest.IE, Endereco: end, Bairro: dest.Bairro, Municipio: dest.Cidade, UF: dest.UF, CEP: dest.CEP, Telefone: dest.Telefone, Email: dest.Email}
	}
	for _, it := range n.Itens {
		ic := it.Impostos.ICMS
		di := DanfeItem{Ordem: it.Ordem, Codigo: it.Codigo, Descricao: it.Descricao, NCM: it.NCM, CST: fmt.Sprintf("%d%s", it.Origem, ic.Situacao), CFOP: it.CFOP, Unidade: it.Unidade, Quantidade: it.Quantidade,
			ValorUnit: it.ValorUnit, Desconto: it.Desconto, ValorTotal: it.Subtotal, BaseICMS: ic.Base, ValorICMS: ic.Valor, AliquotaICMS: ic.Aliquota, ValorIPI: "0.00", AliquotaIPI: "0.0000"}
		if ip := it.Impostos.IPI; ip != nil {
			di.ValorIPI, di.AliquotaIPI = ip.Valor, ip.Aliquota
		}
		d.Itens = append(d.Itens, di)
	}
	for _, p := range n.Pagamentos {
		nome := nomeMeio[p.Meio]
		if nome == "" {
			nome = p.FormaNome
		}
		d.Pagamentos = append(d.Pagamentos, DanfePagamento{Forma: nome, Valor: p.Valor, Troco: p.Troco})
	}
	t := n.Transporte
	d.Transporte = DanfeTransporte{Modalidade: nomeFrete[t.Modalidade], Nome: t.Nome, Documento: t.Documento, IE: t.IE, Endereco: t.Endereco, Municipio: t.Cidade, UF: t.UF,
		Quantidade: t.Volume.Quantidade, Especie: t.Volume.Especie, PesoBruto: t.Volume.PesoBruto, PesoLiquido: t.Volume.PesoLiquido, Marca: t.Volume.Marca, Numeracao: t.Volume.Numeracao}
	if t.Veiculo != nil {
		d.Transporte.Veiculo = veiculoDoDanfe(*t.Veiculo)
	}
	reboques := make([]string, 0, len(t.Reboques))
	for _, r := range t.Reboques {
		reboques = append(reboques, veiculoDoDanfe(r))
	}
	d.Transporte.Reboques = strings.Join(reboques, "; ")
	return d
}

// danfeDe monta os dados do DANFE de uma nota já lida (com a configuração da loja e o XML, quando houver).
func (s *Service) danfeDe(ctx context.Context, tx pgx.Tx, n NotaFiscal) (Danfe, error) {
	cfg, err := lerConfig(ctx, tx, n.LojaID, false)
	if err != nil {
		return Danfe{}, err
	}
	xml, err := xmlDaNota(ctx, tx, n.ID)
	if err != nil {
		return Danfe{}, err
	}
	d := dadosDanfe(n)
	d.Emitente, d.InfoComplementar = parteLoja(cfg), infoComplementar(n, cfg.CRT)
	if x := n.ServidorReserva; x != nil {
		// NT 2013.007, §05.1: o DANFE da contingência traz a justificativa e a data e hora de entrada.
		d.InfoComplementar = strings.TrimSpace("EMITIDA EM CONTINGÊNCIA pelo servidor reserva " + x.Autorizador + " desde " + br.DataHoraBRDe(x.Desde.In(fusoUF(cfg.UF))) + ". Justificativa: " + x.Justificativa + "\n" + d.InfoComplementar)
	}
	d.Logo, err = cadastros.LogoNaTransacao(ctx, tx, s.arquivos, n.LojaID)
	if err != nil {
		return d, err
	}
	d.Precisao, err = num.LerPrecisao(ctx, tx)
	if err != nil {
		return d, err
	}
	if d.Garantia, err = garantiasDaNota(ctx, tx, n); err != nil {
		return d, err
	}
	d.Vias = 1
	if n.Modelo == NFCe && n.FormaEmissao == 9 {
		d.Vias = max(1, regrasDaUF(cfg.UF).ContingenciaViasDanfe)
	}
	aplicarRTC(&d, xml)
	// Os volumes impressos são os do XML. Nota antiga, com XML sem o grupo, imprime o que imprimia (sem marca nem numeração).
	t, vol := &d.Transporte, volumeParaMotor(n.Transporte.Volume)
	switch {
	case strings.Contains(xml, "<vol>") && vol != nil:
		t.Quantidade, t.Especie, t.Marca, t.Numeracao, t.PesoLiquido, t.PesoBruto = vol.Quantidade, vol.Especie, vol.Marca, vol.Numeracao, vol.PesoLiquido, vol.PesoBruto
	case xml == "": // rascunho: os textos como vão no XML; os números como estão, para a pessoa ver o que corrigir
		t.Especie, t.Marca, t.Numeracao = texto.PontuacaoSimples(t.Especie), texto.PontuacaoSimples(t.Marca), texto.PontuacaoSimples(t.Numeracao)
	default:
		t.Marca, t.Numeracao = "", ""
	}
	// Sem o leiaute da NT 2026.010 (rascunho, sem XML), o IBS/CBS segue nas linhas de antes quando a loja emite (revisão da X-27).
	if d.RTC == nil && (xml != "" || cfg.IBSCBSModo != modoEmitir || cfg.CRT != 3) {
		d.Totais.IBSCBS = nil
	}
	if xml != "" {
		d.QRCode, d.URLConsulta = textoXML(reQR, xml), textoXML(reURLCh, xml)
	}
	switch {
	case n.FormaEmissao == 9 && n.Status == "rejeitada":
		d.Aviso = "EMITIDA EM CONTING\u00caNCIA - REJEITADA: " + n.Motivo + ". Regulariza\u00e7\u00e3o pendente."
	case n.FormaEmissao == 9 && n.Status == "rascunho":
		d.Aviso = "EMITIDA EM CONTING\u00caNCIA - Pendente de autoriza\u00e7\u00e3o"
		if n.Simulado {
			d.Aviso += " - SIMULA\u00c7\u00c3O SEM VALOR FISCAL"
		}
	case n.Status == "rascunho" || n.Status == "rejeitada":
		d.Aviso = "RASCUNHO — SEM VALOR FISCAL"
	case n.Status == "inutilizada":
		d.Aviso = "NUMERAÇÃO INUTILIZADA"
	case n.Simulado:
		d.Aviso = "SIMULAÇÃO — SEM VALOR FISCAL"
	case n.Status == "cancelada":
		d.Aviso = "NOTA CANCELADA"
	case n.Status == "denegada":
		d.Aviso = "USO DENEGADO — SEM VALOR FISCAL"
	case n.Ambiente == 2:
		d.Aviso = "AMBIENTE DE HOMOLOGAÇÃO — SEM VALOR FISCAL"
	}
	if n.Modelo == NFe {
		if d.Cartas, err = listarEventos(ctx, tx, "e.nota_id = $1 AND e.tipo = 'carta_correcao' AND e.status = 'registrado'", n.ID); err != nil {
			return d, err
		}
	}
	return d, nil
}

// Danfe devolve os dados para imprimir o DANFE (com login).
func (s *Service) Danfe(ctx context.Context, modelo int, id uuid.UUID) (Danfe, error) {
	if err := modeloValido(modelo); err != nil {
		return Danfe{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return Danfe{}, err
	}
	if err := perms.ExigirImpressao(ctx, "fiscal.notas"); err != nil {
		return Danfe{}, err
	}
	var d Danfe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		d, err = s.danfeDe(ctx, tx, n)
		return err
	})
	return d, err
}

// danfePublico é o que o link público do DANFE aceita: nota emitida ou contingência com o XML offline pronto.
const danfePublico = `(status IN ('autorizada', 'cancelada', 'denegada') OR (forma_emissao=9 AND status IN ('rascunho','rejeitada') AND contingencia_em IS NOT NULL AND xml IS NOT NULL))`

// DanfePorToken abre o DANFE pelo link público (sem login). Só notas já emitidas; o token resolve a empresa.
func (s *Service) DanfePorToken(ctx context.Context, token string) (Danfe, error) {
	var tenant, id uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id FROM app_link_documento('notas_fiscais', $1)`, strings.TrimSpace(token)).Scan(&tenant, &id)
	})
	if err != nil {
		return Danfe{}, linkpublico.Indisponivel()
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Visitante (link)", Tipo: "cliente", Canal: "link"})
	return s.danfeLiberado(ctx, id)
}

// danfeLiberado lê o DANFE para quem não tem login: o contexto já é o da empresa da nota.
func (s *Service) danfeLiberado(ctx context.Context, id uuid.UUID) (Danfe, error) {
	var d Danfe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var aberta bool
		if err := tx.QueryRow(ctx, `SELECT `+danfePublico+` FROM notas_fiscais WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&aberta); err != nil || !aberta {
			return linkpublico.Indisponivel()
		}
		// LINK-01: o token antigo, ainda em texto, é cifrado no primeiro uso
		if _, err := s.links.Estado(ctx, tx, linkpublico.Nota, id); err != nil {
			return err
		}
		n, err := s.lerNota(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		d, err = s.danfeDe(ctx, tx, n)
		return err
	})
	return d, err
}

// ---------- Envio por e-mail ----------

type EnvioEmailInput struct {
	Para      string `json:"para" doc:"Endereço de e-mail do destinatário"`
	Assunto   string `json:"assunto,omitempty" required:"false" maxLength:"200" jsonschema:"assunto do e-mail; vazio: o padrão do documento"`
	Mensagem  string `json:"mensagem,omitempty" required:"false" maxLength:"4000" doc:"Texto do e-mail; o link do DANFE é acrescentado"`
	AnexarPDF *bool  `json:"anexar_pdf,omitempty" required:"false" doc:"Padrão: anexar o PDF do DANFE"`
	AnexarXML *bool  `json:"anexar_xml,omitempty" required:"false" doc:"Padrão: anexar o XML da nota"`
}

type EnvioNota struct {
	ID       uuid.UUID `json:"id"`
	Canal    string    `json:"canal"`
	Destino  string    `json:"destino" sensivel:"contato"`
	Assunto  string    `json:"assunto"`
	Anexos   []string  `json:"anexos"`
	Status   string    `json:"status" enum:"enviado,falhou"`
	Erro     string    `json:"erro"`
	AtorNome string    `json:"ator_nome"`
	CriadoEm time.Time `json:"criado_em"`
}

func (s *Service) Envios(ctx context.Context, modelo int, id uuid.UUID) ([]EnvioNota, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, err
	}
	var out []EnvioNota
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.lerNota(ctx, tx, id, modelo); err != nil {
			return err
		}
		var err error
		out, err = EnviosDoDocumento(ctx, tx, AlvoEnvio{ID: id, Entidade: "nota_fiscal"})
		return err
	})
	return out, err
}

// PermEnviarEmail é o que o envio da nota por e-mail exige (SEG-45): quem emite ou edita notas, o mesmo desenho da NFS-e
// (fiscal.nfse.emitir|fiscal.nfse.editar). Só «ver» não basta, porque o envio manda e-mail de verdade ao cliente e grava o envio.
const PermEnviarEmail = "fiscal.notas.emitir|fiscal.notas.editar"

// EnviarEmail manda o link do DANFE e, por padrão, os anexos XML e PDF. Só notas emitidas (autorizada, cancelada ou denegada).
func (s *Service) EnviarEmail(ctx context.Context, modelo int, id uuid.UUID, in EnvioEmailInput) (EnvioNota, error) {
	if err := modeloValido(modelo); err != nil {
		return EnvioNota{}, err
	}
	if err := perms.Require(perms.SemPlano(ctx), PermEnviarEmail); err != nil {
		return EnvioNota{}, err
	}
	para, envio, err := s.EnvioPronto(ctx, in.Para)
	if err != nil {
		return EnvioNota{}, err
	}
	// 1) lê a nota e o XML; 2) envia o e-mail SEM transação aberta (o SMTP pode demorar); 3) registra o envio.
	var n NotaFiscal
	var msg pmail.Msg
	var danfe *Danfe
	anexos := []string{}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		if n.Status != "autorizada" && n.Status != "cancelada" && n.Status != "denegada" {
			return apperr.Conflict("Só uma nota emitida pode ser enviada por e-mail.")
		}
		cfg, err := lerConfig(ctx, tx, n.LojaID, false)
		if err != nil {
			return err
		}
		// enviar de novo renova a validade do link; o cancelado ganha um novo
		tok, err := s.links.Renovar(ctx, tx, linkpublico.Nota, id, true)
		if err != nil {
			return err
		}
		n.Token, n.Link = tok, s.linkDanfe(tok)
		nome := "cliente"
		if n.Destinatario != nil && n.Destinatario.Nome != "" {
			nome = n.Destinatario.Nome
		}
		assunto, corpo, err := MontarEmailDaNota(ctx, tx, "nfe", in.Assunto, in.Mensagem, map[string]string{"modelo": nomeModelo(modelo), "numero": fmt.Sprint(n.Numero),
			"cliente": nome, "valor": br.Virgula(n.Totais.Total), "data": br.DataBREm(n.Emissao), "empresa": cfg.RazaoSocial}, "Veja o DANFE pelo link: ", n.Link)
		if err != nil {
			return err
		}
		msg = cadastros.EmailComLogo(ctx, tx, s.arquivos, n.LojaID, pmail.Msg{Para: para, Assunto: assunto, Corpo: corpo})
		if in.AnexarXML == nil || *in.AnexarXML {
			var xml *string
			if err := tx.QueryRow(ctx, `SELECT xml FROM notas_fiscais WHERE id = $1`, id).Scan(&xml); err != nil {
				return err
			}
			if xml != nil && *xml != "" {
				nome := n.Chave
				if nome == "" {
					nome = fmt.Sprint(n.Numero)
				}
				msg.Anexos = append(msg.Anexos, pmail.Anexo{Nome: nome + "-nfe.xml", Tipo: "application/xml", Dados: []byte(*xml)})
				anexos = append(anexos, nome+"-nfe.xml")
			}
		}
		if in.AnexarPDF == nil || *in.AnexarPDF {
			d, err := s.danfeDe(ctx, tx, n)
			if err != nil {
				return err
			}
			danfe = &d
		}
		return nil
	})
	if err != nil {
		return EnvioNota{}, err
	}
	if danfe != nil {
		arq, err := arquivoDanfe(*danfe)
		if err != nil {
			return EnvioNota{}, err
		}
		msg.Anexos = append(msg.Anexos, pmail.Anexo{Nome: arq.Nome, Tipo: MIMEPDF, Dados: arq.Dados})
		anexos = append(anexos, arq.Nome)
	}
	return s.EnviarERegistrar(ctx, AlvoEnvio{ID: id, Entidade: "nota_fiscal"}, para, envio, msg, anexos)
}
