package notasservico

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

type CancelamentoServicoInput struct {
	Motivo        int    `json:"motivo" enum:"1,2,9" doc:"1 erro na emissão, 2 serviço não prestado, 9 outros"`
	Justificativa string `json:"justificativa" minLength:"15" maxLength:"255" doc:"De 15 a 255 caracteres"`
}

// montarDPS converte a nota (já calculada) na DPS nacional. O que a referência tem e o padrão nacional não tem
// (base e valor do ISS digitados, "descontar impostos", PIS/COFINS) fica só no cálculo local: veja docs/modulos/07b-nfse-motor.md.
func (s *Service) montarDPS(ctx context.Context, tx pgx.Tx, n NotaServico) (fiscal.DPS, error) {
	cfg, err := s.configDaNota(ctx, tx, n)
	if err != nil {
		return fiscal.DPS{}, err
	}
	var tel, email string
	if err := tx.QueryRow(ctx, `SELECT telefone, email FROM fiscal_lojas WHERE loja_id = $1`, n.LojaID).Scan(&tel, &email); err != nil {
		return fiscal.DPS{}, err
	}
	agora := time.Now().In(brt)
	emissao := n.Emissao.In(brt)
	if limite := agora.Add(-time.Minute); emissao.After(limite) {
		emissao = limite // a Sefin recusa DPS com data no futuro
	}
	comp, ok := br.DataISOEm(n.Competencia, brt)
	if !ok {
		return fiscal.DPS{}, apperr.Invalid(map[string]string{"competencia": "Competência inválida."})
	}
	prestador := fiscal.PrestadorNFSe{
		PessoaNFSe: fiscal.PessoaNFSe{Documento: br.Doc(cfg.Empresa.CNPJ), InscricaoMunicipal: cfg.IM, Nome: cfg.Empresa.RazaoSocial, Telefone: foneNFSe(tel), Email: strings.TrimSpace(email)},
		Regime:     regimeNFSe(cfg),
	}
	d := fiscal.DPS{
		Ambiente: fiscal.Ambiente(n.Ambiente), Serie: n.Serie, Numero: n.Numero, Emissao: emissao, Competencia: comp,
		MunicipioEmissao: cfg.Empresa.CodigoMunicipio, Prestador: prestador,
	}
	if t := n.Tomador; t != nil {
		p := &fiscal.PessoaNFSe{Documento: t.Documento, InscricaoMunicipal: t.IM, Nome: t.Nome, Telefone: foneNFSe(t.Telefone), Email: strings.TrimSpace(t.Email)}
		if len(t.CEP) == 8 && len(t.CodigoMunicipio) == 7 && t.Logradouro != "" && t.Numero != "" && t.Bairro != "" {
			p.Endereco = &fiscal.Endereco{Logradouro: t.Logradouro, Numero: t.Numero, Complemento: t.Complemento, Bairro: t.Bairro, CodigoMunicipio: t.CodigoMunicipio, CEP: t.CEP}
		}
		d.Tomador = p
	}
	local := cfg.Empresa.CodigoMunicipio
	if n.LocalPrestacao {
		local = n.MunicipioPrestacao
	}
	d.Servico = fiscal.ServicoNFSe{CodigoTributacaoNacional: n.CodigoTributacao, CodigoTributacaoMunicipal: n.CodigoMunicipal, NBS: n.NBS, Descricao: n.Descricao, MunicipioPrestacao: local,
		InformacoesComplementares: infoComplementar(cfg.InfoComplementar, n.Informacoes)}
	if cfg.Obra && n.Obra != nil && permiteObra(n.CodigoTributacao) {
		d.Servico.Obra = n.Obra.obraDPS()
	}
	d.Valores = fiscal.ValoresNFSe{Servicos: n.Totais.Servicos, NaoInformarTributos: true}
	if n.Totais.Descontos != "0.00" {
		d.Valores.DescontoIncondicionado = n.Totais.Descontos
	}
	if n.Totais.Deducoes != "0.00" {
		d.Valores.DeducaoReducao = n.Totais.Deducoes
	}
	iss := fiscal.ISSQNNFSe{Tributacao: 1, Retencao: 1}
	if n.ISSRetido {
		iss.Retencao = 2
	}
	if n.AliquotaISS != "0.00" {
		iss.Aliquota = n.AliquotaISS
	}
	switch n.Natureza {
	case "imune":
		iss.Tributacao, iss.Aliquota, iss.Retencao = 2, "", 1
		iss.TipoImunidade = n.TipoImunidade
	case "susp_judicial":
		iss.Suspensao = &fiscal.SuspensaoISSNFSe{Tipo: 1, Processo: n.ProcessoSuspensao}
	case "susp_procedimento":
		iss.Suspensao = &fiscal.SuspensaoISSNFSe{Tipo: 2, Processo: n.ProcessoSuspensao}
	}
	d.ISSQN = iss
	d.Leiaute = cfg.leiaute(n.Ambiente)
	// Só as retenções com valor: IR, CSLL e INSS (contribuição previdenciária) viram vRetIRRF, vRetCSLL e vRetCP.
	// PIS e COFINS ficam no cálculo local: a DPS pede CST e tipo de retenção que a tela não coleta.
	nz := func(v string) string {
		if v == "0.00" {
			return ""
		}
		return v
	}
	d.Federais = fiscal.TributosFederaisNFSe{IRRF: nz(n.Totais.IR), CSLL: nz(n.Totais.CSLL), INSS: nz(n.Totais.INSS)}
	if cfg.IBSCBSModo == "emitir" {
		g, err := s.ibscbsDPS(ctx, cfg, n, comp, d.Tomador)
		if err != nil {
			return fiscal.DPS{}, err
		}
		d.IBSCBS = g
	}
	return d, nil
}

// ibscbsDPS monta o infDPS/IBSCBS: a classificação do serviço vem do NBS (rtc_classif_nbs_indop_lc) na competência da nota; os valores
// de IBS e CBS são calculados e devolvidos pela Sefin. Sem NBS ou sem classificação única, a emissão para com a explicação.
// Em produção precisa da liberação da loja (rtc-55); devolve nil quando a nota liberada segue sem o grupo (MEI e Simples antes de 2027).
func (s *Service) ibscbsDPS(ctx context.Context, cfg ConfigNFSe, n NotaServico, comp time.Time, tomador *fiscal.PessoaNFSe) (*fiscal.IBSCBSDPS, error) {
	producao := n.Ambiente == int(fiscal.Producao)
	v102 := cfg.leiaute(n.Ambiente) == nfse.Versao102
	if producao {
		if !cfg.IBSCBSProducao {
			return nil, apperr.InvalidMsg(msgIBSCBSDesligado)
		}
		if !ibscbsNaProducao(cfg.Regime, comp.Format("2006-01-02")) {
			return nil, nil
		}
	}
	if len(n.NBS) != 9 {
		return nil, apperr.Invalid(map[string]string{"nbs": "Para enviar o IBS/CBS informe o NBS do serviço (9 números)."})
	}
	ref, err := s.fiscal.ReferenciaRTC(ctx)
	if err != nil {
		return nil, err
	}
	if ref.ImpostoSeletivoNBS(n.NBS, comp.Format("2006-01-02")) {
		return nil, apperr.InvalidMsg("IBS/CBS: " + msgISServico(n.NBS))
	}
	c, err := ref.ResolverNFSe(n.NBS, comp.Format("2006-01-02"), n.IBSCBSIndOp, n.IBSCBSClassTrib)
	if err != nil {
		return nil, apperr.InvalidMsg("IBS/CBS: " + err.Error() + ".")
	}
	g := &fiscal.IBSCBSDPS{IndicadorOperacao: c.IndicadorOperacao, CST: c.CST, Classificacao: c.Classificacao}
	if consumoPessoal(n.Tomador) {
		g.FinalidadeConsumo = 1
	}
	// No 1.02, CST sem tributação (isenção, imunidade) vai sem cIndOp (E0859); com tributação o cIndOp é obrigatório (E0860).
	if v102 && !ref.TemGrupoValores(c.CST, comp.Format("2006-01-02")) {
		g.SemIndicador, g.IndicadorOperacao = true, ""
	}
	var msg string
	switch {
	case v102:
		msg = recusaIBSCBS102(n.CodigoTributacao, g.IndicadorOperacao, tomador)
	case producao:
		msg = recusaIBSCBSProducao(n.CodigoTributacao, g.IndicadorOperacao, tomador)
	}
	if msg != "" {
		return nil, apperr.InvalidMsg(msg)
	}
	g.LiberadoProducao = producao
	return g, nil
}

// consumoPessoal: o tomador é pessoa física (CPF = 11 posições numéricas). O CNPJ alfanumérico tem 14 posições e não
// pode ser contado só pelos números, que com 3 letras somam 11.
func consumoPessoal(t *TomadorServico) bool {
	return t != nil && br.DigitosExatos(br.Doc(t.Documento), 11)
}

// infoComplementar junta as informações da loja (saem em toda NFS-e) e as da nota, nesta ordem, para o xInfComp e o DANFSe.
func infoComplementar(loja, nota string) string {
	var p []string
	for _, x := range []string{loja, nota} {
		if x = strings.TrimSpace(x); x != "" {
			p = append(p, x)
		}
	}
	return strings.Join(p, "\n")
}

func foneNFSe(s string) string {
	d := br.Digits(s)
	if len(d) < 6 || len(d) > 20 {
		return ""
	}
	return d
}

// foraDoLeiaute: o que o TSString do XSD não aceita (controle, inclusive quebra de linha, e tudo acima de Latin-1).
func foraDoLeiaute(r rune) bool { return r < ' ' || r > 0xFF }

// recusaDoLeiaute diz em quais campos está o caractere que o XSD recusa; sem achar, devolve o erro da validação.
func recusaDoLeiaute(ctx context.Context, d fiscal.DPS, erro error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var onde []string
	ver := func(campo string, valores ...string) {
		if strings.ContainsFunc(strings.Join(valores, ""), foraDoLeiaute) {
			onde = append(onde, campo)
		}
	}
	ver("informações complementares", texto.Espacos(d.Servico.InformacoesComplementares))
	if t := d.Tomador; t != nil {
		ver("nome do tomador", t.Nome)
		if a := t.Endereco; a != nil {
			ver("endereço do tomador", a.Logradouro, a.Numero, a.Complemento, a.Bairro)
		}
	}
	if o := d.Servico.Obra; o != nil && o.Endereco != nil {
		a := o.Endereco
		ver("endereço da obra", a.Logradouro, a.Numero, a.Complemento, a.Bairro)
	}
	if len(onde) == 0 {
		return apperr.InvalidMsg("A DPS não passou na validação do leiaute nacional: " + erro.Error() + ".")
	}
	return apperr.InvalidMsg("A DPS não passou no leiaute nacional. Retire emojis e símbolos especiais (como travessão ou aspas curvas) de: " + strings.Join(onde, ", ") + ".")
}

// valorXML devolve o texto do primeiro elemento com esse nome local (sem espaço de nomes).
func valorXML(b []byte, nome string) string {
	dec := xml.NewDecoder(strings.NewReader(string(b)))
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if el, ok := tok.(xml.StartElement); ok && el.Name.Local == nome {
			var v string
			if dec.DecodeElement(&v, &el) == nil {
				return strings.TrimSpace(v)
			}
			return ""
		}
	}
}

// aprovar grava o retorno de uma NFS-e aceita.
func (s *Service) aprovar(ctx context.Context, tx pgx.Tx, n NotaServico, ret fiscal.RetornoNFSe) error {
	quando := time.Now()
	if t, err := time.Parse(time.RFC3339, valorXML(ret.XML, "dhProc")); err == nil {
		quando = t
	}
	incid := n.MunicipioIncidencia
	if ret.MunicipioIncidencia != "" {
		incid = ret.MunicipioIncidencia
	}
	numero := valorXML(ret.XML, "nNFSe")
	if numero == "" && ret.Simulado {
		numero = strconv.FormatInt(n.Numero, 10) // o emissor simulado não numera: mostra o nDPS para a tela ter o que exibir
	}
	if _, err := tx.Exec(ctx, `UPDATE notas_servico SET status='aprovada', id_dps=coalesce(nullif($2,''), id_dps), chave=$3, numero_nfse=nullif($4,''), xml=$5, autorizada_em=$6, municipio_incidencia=$7,
			simulada=$8, motivo=$9, busca=$10, verificacao_xml=$11, updated_at=now() WHERE id = $1`,
		n.ID, ret.IdDPS, ret.Chave, numero, string(ret.XML), quando, incid, ret.Simulado, ret.Mensagem(), buscaNota(func() NotaServico { n.NumeroNFSe = numero; return n }()), sefaz.VerificarNFSeRecebida(ret.XML)); err != nil {
		return db.ConflitoEmCampo(err, "chave", "Já existe uma nota com esta chave de acesso.")
	}
	dados := map[string]any{"chave": ret.Chave, "numero_nfse": numero, "simulada": ret.Simulado}
	if ret.MunicipioIncidencia != "" && ret.MunicipioIncidencia != n.MunicipioIncidencia {
		dados["incidencia_informada"] = n.MunicipioIncidencia
		dados["incidencia_sefin"] = ret.MunicipioIncidencia
	}
	if err := s.concluirSubstituicao(ctx, tx, n, numero); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "nota_servico", n.ID, "aprovada", dados)
}

func (s *Service) gravarMotivo(ctx context.Context, tx pgx.Tx, id uuid.UUID, status, motivo, evento string) error {
	if _, err := tx.Exec(ctx, `UPDATE notas_servico SET status = $2, motivo = $3, updated_at = now() WHERE id = $1`, id, status, motivo); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "nota_servico", id, evento, map[string]any{"motivo": motivo})
}

// leiauteEnviado é o leiaute em que a nota saiu (o da DPS guardada; sem ela, o do XML): consulta e cancelamento vão por ele, mesmo
// que a chave da loja tenha mudado depois.
func leiauteEnviado(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var x string
	if err := tx.QueryRow(ctx, `SELECT coalesce(nullif(xml_dps,''), xml, '') FROM notas_servico WHERE id = $1`, id).Scan(&x); err != nil {
		return "", err
	}
	return nfse.LeiauteDoXML([]byte(x)), nil
}

// configDaNota é a configuração da loja com o leiaute em que a nota sai: a substituta segue o da original, o resto o da loja.
func (s *Service) configDaNota(ctx context.Context, tx pgx.Tx, n NotaServico) (ConfigNFSe, error) {
	cfg, err := s.lerConfig(ctx, tx, n.LojaID, false)
	if err != nil || n.Substitui == nil {
		return cfg, err
	}
	leiaute, err := leiauteEnviado(ctx, tx, n.Substitui.ID)
	if err != nil {
		return cfg, err
	}
	return cfg.comLeiaute(n.Ambiente, leiaute), nil
}

// Emitir transmite a NFS-e pelo emissor nacional. A DPS e o IdDPS são gravados ANTES do envio (a nota fica "enviando"):
// se a resposta se perder, a nota continua enviando e Consultar descobre o que a Sefin fez, sem reenviar às cegas.
func (s *Service) Emitir(ctx context.Context, id uuid.UUID) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.emitir"); err != nil {
		return NotaServico{}, err
	}
	return s.emitir(ctx, id)
}

func (s *Service) emitir(ctx context.Context, id uuid.UUID) (NotaServico, error) {
	var previa NotaServico
	var leiaute string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if previa, err = s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		cfg, err := s.configDaNota(ctx, tx, previa)
		leiaute = cfg.leiaute(previa.Ambiente)
		return err
	}); err != nil {
		return NotaServico{}, err
	}
	emissor, fechar, err := s.emissor(ctx, previa.LojaID, fiscal.Ambiente(previa.Ambiente), leiaute)
	if err != nil {
		return NotaServico{}, err
	}
	defer fechar()

	var n NotaServico
	var dps fiscal.DPS
	var subst *fiscal.SubstituicaoNFSe
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if n, err = s.lerNota(ctx, tx, id, true); err != nil {
			return err
		}
		if n.Status == Enviando {
			return apperr.Conflict("Esta nota já foi enviada e a resposta ainda não chegou. Use Consultar antes de tentar de novo.")
		}
		if !n.PodeEmitir {
			return apperr.Conflict("Essa nota já foi emitida.")
		}
		if n.Status == Reprovada { // enviar de novo a torna ativa de novo
			if err := outraAtiva(ctx, tx, n.PedidoID, n.ID); err != nil {
				return err
			}
		}
		if len(n.Avisos) > 0 {
			return apperr.InvalidMsg("A nota ainda não pode ser emitida. Falta: " + strings.Join(n.Avisos, "; ") + ".")
		}
		if dps, err = s.montarDPS(ctx, tx, n); err != nil {
			return err
		}
		if subst, err = s.substituicaoDaEmissao(ctx, tx, n); err != nil {
			return err
		}
		completa := dps
		completa.Substituicao = subst
		xmlDPS, idDPS, err := nfse.GerarDPS(completa)
		if err != nil {
			return apperr.InvalidMsg("A DPS não passou na validação: " + err.Error() + ".")
		}
		// O XSD oficial é conferido ANTES de a nota ficar "enviando": o que ele recusa nunca sairia do servidor.
		if err := nfse.ValidarXSD(ctx, completa.Ambiente, nfse.Esquema("DPS", completa.Leiaute), xmlDPS, ""); err != nil {
			return recusaDoLeiaute(ctx, completa, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE notas_servico SET status = 'enviando', id_dps = $2, xml_dps = $3, emissao = $4, motivo = NULL, updated_at = now() WHERE id = $1`, id, idDPS, string(xmlDPS), dps.Emissao); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "nota_servico", id, "emissao_iniciada", map[string]any{"id_dps": idDPS, "ambiente": n.Ambiente})
	})
	if err != nil {
		return NotaServico{}, err
	}

	var ret fiscal.RetornoNFSe
	var errEnvio error
	if subst != nil {
		ret, errEnvio = emissor.Substituir(ctx, dps, *subst)
	} else {
		ret, errEnvio = emissor.Emitir(ctx, dps)
	}

	// A resposta é gravada mesmo que o cliente tenha desistido da requisição.
	gravar := context.WithoutCancel(ctx)
	var out NotaServico
	var antes nfse.ErroAntesDoEnvio
	if errors.As(errEnvio, &antes) {
		// Falha local: nada saiu do servidor, então a nota volta como estava e pode ser corrigida e emitida de novo.
		msg := "Nada foi enviado à Sefin: " + errEnvio.Error() + ". Tente emitir de novo."
		if err := s.db.Tx(gravar, func(tx pgx.Tx) error {
			return s.gravarMotivo(gravar, tx, id, n.Status, msg, "envio_nao_iniciado")
		}); err != nil {
			return NotaServico{}, err
		}
		return NotaServico{}, apperr.InvalidMsg(msg)
	}
	err = s.db.Tx(gravar, func(tx pgx.Tx) error {
		switch {
		case errEnvio != nil:
			// Resultado incerto: nunca é aprovação nem rejeição definitiva.
			msg := "Não foi possível confirmar o envio: " + errEnvio.Error() + " Use Consultar antes de tentar de novo."
			if err := s.gravarMotivo(gravar, tx, id, Enviando, msg, "envio_incerto"); err != nil {
				return err
			}
		case nfse.DPSDuplicada(ret):
			// A Sefin já tem esta DPS: ela pode ter sido autorizada num envio anterior que se perdeu. Não é rejeição: Consultar traz a NFS-e.
			if err := s.gravarMotivo(gravar, tx, id, Enviando, "A Sefin informa que já recebeu esta DPS. Use Consultar para trazer a NFS-e antes de tentar de novo.", "envio_incerto"); err != nil {
				return err
			}
		case len(ret.Erros) > 0:
			if err := s.gravarMotivo(gravar, tx, id, Reprovada, ret.Mensagem(), "reprovada"); err != nil {
				return err
			}
		case ret.Aceita():
			if err := s.aprovar(gravar, tx, n, ret); err != nil {
				return err
			}
		default:
			if err := s.gravarMotivo(gravar, tx, id, Enviando, "A Sefin respondeu sem a NFS-e. Use Consultar antes de tentar de novo.", "envio_incerto"); err != nil {
				return err
			}
		}
		var err error
		out, err = s.lerNota(gravar, tx, id, false)
		return err
	})
	return out, err
}

// Consultar pergunta à Sefin o que aconteceu com a nota: descobre a chave de uma DPS enviada sem resposta
// (ou confirma que a Sefin não a recebeu, e então ela pode ser reenviada) e atualiza o XML e a situação.
func (s *Service) Consultar(ctx context.Context, id uuid.UUID) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.emitir"); err != nil {
		return NotaServico{}, err
	}
	var n NotaServico
	var leiaute string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if n, err = s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		leiaute, err = leiauteEnviado(ctx, tx, id)
		return err
	}); err != nil {
		return NotaServico{}, err
	}
	if !n.PodeConsultar {
		return NotaServico{}, apperr.Conflict("Só é possível consultar notas já enviadas à Sefin.")
	}
	emissor, fechar, err := s.emissor(ctx, n.LojaID, fiscal.Ambiente(n.Ambiente), leiaute)
	if err != nil {
		return NotaServico{}, err
	}
	defer fechar()

	chave := n.Chave
	var ret fiscal.RetornoNFSe
	var errConsulta error
	semChave := (n.Status == Enviando || n.Status == Reprovada) && chave == "" // a Sefin pode ter autorizado uma DPS que o ERP deu por perdida ou rejeitada
	if semChave {
		ret, errConsulta = emissor.ConsultarDPS(ctx, n.IDDPS)
		if errConsulta == nil && len(ret.Erros) == 0 && ret.Chave != "" {
			chave = ret.Chave
		}
	}
	if errConsulta == nil && chave != "" {
		ret, errConsulta = emissor.Consultar(ctx, chave)
	}

	gravar := context.WithoutCancel(ctx)
	var out NotaServico
	err = s.db.Tx(gravar, func(tx pgx.Tx) error {
		atual, err := s.lerNota(gravar, tx, id, true)
		if err != nil {
			return err
		}
		switch {
		case errConsulta != nil:
			// Erro de rede, TLS ou HTTP: não diz nada sobre a DPS. A nota fica como está.
			err = s.gravarMotivo(gravar, tx, id, atual.Status, "Não foi possível consultar agora: "+errConsulta.Error(), "consulta_falhou")
		case semChave && nfse.DPSNaoEncontrada(ret):
			// Só um código da própria Sefin diz que ela não tem esta DPS: aí a nota é de novo um rascunho que pode ser corrigido e enviado.
			if atual.Status == Reprovada { // já reprovada: o motivo da rejeição continua sendo o que a Sefin disse
				err = audit.Log(gravar, tx, "nota_servico", id, "consulta_nao_recebida", nil)
			} else {
				err = s.gravarMotivo(gravar, tx, id, Reprovada, "A Sefin não tem esta DPS. Confira os dados e envie de novo.", "consulta_nao_recebida")
			}
		case len(ret.Erros) > 0:
			err = s.gravarMotivo(gravar, tx, id, atual.Status, ret.Mensagem(), "consulta_erro")
		case (atual.Status == Enviando || atual.Status == Reprovada) && ret.Aceita():
			if atual.Status == Reprovada { // a Sefin autorizou a DPS que o ERP tinha como reprovada: a venda não pode ter outra nota ativa
				if err = outraAtiva(gravar, tx, atual.PedidoID, atual.ID); err != nil {
					return err
				}
			}
			ret.IdDPS = atual.IDDPS
			err = s.aprovar(gravar, tx, atual, ret)
		case len(ret.XML) == 0 && ret.IdEvento == "":
			err = s.gravarMotivo(gravar, tx, id, atual.Status, "A Sefin respondeu sem a NFS-e. Tente consultar de novo em instantes.", "consulta_falhou")
		case atual.Status == Aprovada && ret.IdEvento != "":
			if _, err = tx.Exec(gravar, `UPDATE notas_servico SET status='cancelada', cancelada_em=now(), xml_evento=$2, xml=$3, verificacao_xml=$4, updated_at=now() WHERE id = $1`, id, string(ret.XMLEvento), string(ret.XML), sefaz.VerificarNFSeRecebida(ret.XML)); err == nil {
				err = audit.Log(gravar, tx, "nota_servico", id, "cancelada", map[string]any{"origem": "consulta"})
			}
		default:
			if _, err = tx.Exec(gravar, `UPDATE notas_servico SET xml = $2, verificacao_xml = $3, updated_at = now() WHERE id = $1`, id, string(ret.XML), sefaz.VerificarNFSeRecebida(ret.XML)); err == nil {
				err = audit.Log(gravar, tx, "nota_servico", id, "consultada", nil)
			}
		}
		if err != nil {
			return err
		}
		out, err = s.lerNota(gravar, tx, id, false)
		return err
	})
	return out, err
}

// Cancelar pede o cancelamento (evento e101101) da NFS-e aprovada.
func (s *Service) Cancelar(ctx context.Context, id uuid.UUID, in CancelamentoServicoInput) (NotaServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.emitir"); err != nil {
		return NotaServico{}, err
	}
	f := apperr.Fields{}
	if in.Motivo != 1 && in.Motivo != 2 && in.Motivo != 9 {
		f.Add("motivo", "Escolha o motivo do cancelamento.")
	}
	in.Justificativa = strings.TrimSpace(in.Justificativa)
	if n := len([]rune(in.Justificativa)); n < 15 || n > 255 {
		f.Add("justificativa", "A justificativa tem de 15 a 255 caracteres.")
	}
	if err := f.Err(); err != nil {
		return NotaServico{}, err
	}
	var n NotaServico
	var cnpj, leiaute string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if n, err = s.lerNota(ctx, tx, id, false); err != nil {
			return err
		}
		if leiaute, err = leiauteEnviado(ctx, tx, id); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT coalesce(cnpj,'') FROM lojas WHERE id = $1`, n.LojaID).Scan(&cnpj)
	}); err != nil {
		return NotaServico{}, err
	}
	if n.Origem == "importada" {
		return NotaServico{}, apperr.Conflict("Esta NFS-e foi importada do XML de outro sistema: cancele-a no sistema que a emitiu.")
	}
	if !n.PodeCancelar || n.Chave == "" {
		return NotaServico{}, apperr.Conflict("Só é possível cancelar uma NFS-e aprovada.")
	}
	if n.SubstituidaPor != nil && n.SubstituidaPor.Status == Enviando {
		return NotaServico{}, apperr.Conflict("Há uma substituição desta nota aguardando a resposta da Sefin. Consulte a nota substituta antes de cancelar.")
	}
	emissor, fechar, err := s.emissor(ctx, n.LojaID, fiscal.Ambiente(n.Ambiente), leiaute)
	if err != nil {
		return NotaServico{}, err
	}
	defer fechar()
	ret, err := emissor.Cancelar(ctx, fiscal.CancelamentoNFSe{Leiaute: leiaute, Chave: n.Chave, DocumentoAutor: br.Doc(cnpj), Justificativa: in.Justificativa, Motivo: in.Motivo, Data: time.Now().In(brt).Add(-time.Minute)})
	if err != nil {
		return NotaServico{}, apperr.InvalidMsg("Não foi possível confirmar o cancelamento: " + err.Error() + " Use Consultar para ver se a Sefin o registrou.")
	}
	if len(ret.Erros) > 0 {
		return NotaServico{}, apperr.InvalidMsg(ret.Mensagem())
	}
	if !ret.Aceita() {
		return NotaServico{}, apperr.InvalidMsg("A Sefin respondeu sem registrar o cancelamento. Use Consultar antes de tentar de novo.")
	}
	gravar := context.WithoutCancel(ctx)
	var out NotaServico
	err = s.db.Tx(gravar, func(tx pgx.Tx) error {
		if _, err := tx.Exec(gravar, `UPDATE notas_servico SET status='cancelada', cancelada_em=now(), motivo_cancelamento=$2, xml_evento=$3, updated_at=now() WHERE id = $1`, id, in.Justificativa, string(ret.XMLEvento)); err != nil {
			return err
		}
		if err := audit.Log(gravar, tx, "nota_servico", id, "cancelada", map[string]any{"motivo": in.Motivo, "justificativa": in.Justificativa, "simulada": ret.Simulado}); err != nil {
			return err
		}
		var err error
		out, err = s.lerNota(gravar, tx, id, false)
		return err
	})
	return out, err
}

// XML devolve o XML da NFS-e (aprovada ou cancelada) ou, antes disso, o da DPS enviada.
func (s *Service) XML(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return nil, "", err
	}
	var x, dps *string
	var chave *string
	var numero int64
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT xml, xml_dps, chave, numero FROM notas_servico WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&x, &dps, &chave, &numero)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Nota de serviço")
		}
		return err
	})
	if err != nil {
		return nil, "", err
	}
	switch {
	case x != nil && *x != "":
		return []byte(*x), "NFSe-" + num.Str(chave) + ".xml", nil
	case dps != nil && *dps != "":
		return []byte(*dps), fmt.Sprintf("DPS-%d.xml", numero), nil
	}
	return nil, "", apperr.Conflict("Esta nota ainda não foi enviada: não há XML.")
}
