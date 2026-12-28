package notas

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// ---------- Leitura do XML da NF-e (nfeProc ou NFe) ----------

// nfeLida é o XML lido por nfexml.Ler mais a regra da importação: chave válida, protocolo e os campos numéricos já convertidos.
type nfeLida struct {
	nfe            nfexml.NFe
	ide            inteirosXML
	nItens         []int // o nItem de cada det, na ordem de nfe.InfNFe.Det
	chave          string
	protocolo      string
	chaveProtocolo string
	cstat          int
	recebida       time.Time
	temProc        bool
}

// inteirosXML são os campos da NF-e que a importação lê como número (a nfexml os guarda como texto).
type inteirosXML struct {
	Mod, Serie, TpNF, TpImp, IdDest, FinNFe, Final, Pres, TpAmb, ModFrete, IndIE int
	NNF                                                                          int64
}

// inteirosDoXML converte e confere os campos numéricos: um valor que não é número é «XML inválido», como era quando o campo
// da declaração era int.
func inteirosDoXML(n nfexml.NFe) (inteirosXML, []int, error) {
	inf := n.InfNFe
	var out inteirosXML
	var err error
	for _, c := range []struct {
		texto string
		dest  *int
	}{
		{inf.Ide.Mod, &out.Mod}, {inf.Ide.Serie, &out.Serie}, {inf.Ide.TpNF, &out.TpNF}, {inf.Ide.TpImp, &out.TpImp},
		{inf.Ide.IdDest, &out.IdDest}, {inf.Ide.FinNFe, &out.FinNFe}, {inf.Ide.Final, &out.Final}, {inf.Ide.Pres, &out.Pres},
		{inf.Ide.TpAmb, &out.TpAmb}, {inf.Transp.ModFrete, &out.ModFrete}, {inf.Dest.IndIE, &out.IndIE},
	} {
		if *c.dest, err = nfexml.Int(c.texto); err != nil {
			return out, nil, err
		}
	}
	if out.NNF, err = nfexml.Int64(inf.Ide.NNF); err != nil {
		return out, nil, err
	}
	itens := make([]int, len(inf.Det))
	for i, dt := range inf.Det {
		if itens[i], err = nfexml.Int(dt.NItem); err != nil {
			return out, nil, err
		}
	}
	return out, itens, nil
}

func (l nfeLida) autorizada() bool {
	return l.temProc && fiscal.CStatAutorizado(l.cstat)
}

const mensagemSemProtocolo = "O XML não tem o protocolo de autorização (nfeProc). Envie o arquivo da nota autorizada."

// conferirProtocolo exige a autorização: protocolo presente, cStat autorizado e chave do protocolo igual à da nota.
func (l nfeLida) conferirProtocolo() error {
	if !l.autorizada() || strings.TrimSpace(l.protocolo) == "" {
		return apperr.InvalidMsg(mensagemSemProtocolo)
	}
	if strings.TrimSpace(l.chaveProtocolo) != l.chave {
		return apperr.InvalidMsg("A chave de acesso do protocolo não corresponde à chave da NF-e.")
	}
	return nil
}

func lerNFeXML(conteudo []byte) (nfeLida, error) {
	var out nfeLida
	raiz, err := validarDocumentoXML(conteudo)
	if err != nil {
		return out, err
	}
	invalido := apperr.InvalidMsg("Este arquivo não é um XML de NF-e válido.")
	l, err := nfexml.Ler(conteudo)
	if err != nil || l.ErroProtocolo != nil || (raiz != "nfeProc" && raiz != "NFe") || l.NFe.InfNFe.ID == "" {
		return out, invalido
	}
	out.nfe, out.chaveProtocolo = l.NFe, l.ChaveProtocolo
	out.protocolo, out.cstat, out.temProc, out.recebida = l.Protocolo, l.CStat, l.TemProc, l.Recebida
	if out.ide, out.nItens, err = inteirosDoXML(out.nfe); err != nil {
		return out, invalido
	}
	out.chave = out.nfe.Chave()
	if err := sefaz.ValidarChave(out.chave); err != nil {
		return out, apperr.InvalidMsg("A chave de acesso do XML é inválida: " + err.Error() + ".")
	}
	return out, nil
}

// folhas junta as tags folha de um grupo de imposto (ICMS00, ICMSSN102, IPITrib, PISAliq…); vale a primeira ocorrência.
// O texto de cada tag é lido inteiro: comentários e CDATA no meio do valor não o cortam.
func folhas(inner []byte) map[string]string {
	m := map[string]string{}
	sefaz.TextosXML(inner, func(nome, texto string) {
		if texto == "" {
			return
		}
		if _, ok := m[nome]; !ok {
			m[nome] = texto
		}
	})
	return m
}

func dv(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return num.S2(num.DecOuZero(v))
	}
	return "0.00"
}

func taxa(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return s4(num.DecOuZero(v))
	}
	return "0.0000"
}

func impostosDoXML(im nfexml.Imposto) ImpostosItem {
	ic, ip, pi, co := folhas(im.ICMS.Inner), folhas(im.IPI.Inner), folhas(im.PIS.Inner), folhas(im.COFINS.Inner)
	sit := ic["CST"]
	if sit == "" {
		sit = ic["CSOSN"]
	}
	orig, _ := strconv.Atoi(ic["orig"])
	imp := ImpostosItem{Avisos: []string{}, TributosAprox: "0.00"}
	imp.ICMS = ICMSItem{Situacao: sit, Origem: orig, Base: dv(ic, "vBC"), Aliquota: taxa(ic, "pICMS"), Valor: dv(ic, "vICMS"), ValorDiferido: dv(ic, "vICMSDif"),
		BaseST: dv(ic, "vBCST"), AliquotaST: taxa(ic, "pICMSST"), ValorST: dv(ic, "vICMSST"), BaseSTRetida: dv(ic, "vBCSTRet"), ValorSTRetido: dv(ic, "vICMSSTRet"),
		ValorFCP: dv(ic, "vFCP"), ValorSubstituto: dv(ic, "vICMSSubstituto"), AliquotaCredito: taxa(ic, "pCredSN"), ValorCredito: dv(ic, "vCredICMSSN")}
	if len(ip) > 0 {
		imp.IPI = &IPIItem{Situacao: ip["CST"], Enquadramento: ip["cEnq"], Base: dv(ip, "vBC"), Aliquota: taxa(ip, "pIPI"), Valor: dv(ip, "vIPI")}
	}
	imp.PIS = PISCOFINSItem{Situacao: pi["CST"], Base: dv(pi, "vBC"), Aliquota: taxa(pi, "pPIS"), Valor: dv(pi, "vPIS")}
	imp.COFINS = PISCOFINSItem{Situacao: co["CST"], Base: dv(co, "vBC"), Aliquota: taxa(co, "pCOFINS"), Valor: dv(co, "vCOFINS")}
	imp.IBSCBS = IBSCBSItem{Base: "0.00", ValorCBS: "0.00", ValorIBSUF: "0.00", ValorIBSMun: "0.00"}
	return imp
}

// ---------- Importar XML de notas emitidas ----------

type ArquivoXML struct {
	Nome     string
	Conteudo []byte
}

type ImportacaoOpcoes struct {
	Notas           bool `json:"notas" doc:"Cadastrar as NF-e que ainda não estão na lista"`
	Clientes        bool `json:"clientes" doc:"Cadastrar os destinatários que não estão cadastrados"`
	Produtos        bool `json:"produtos" doc:"Cadastrar os itens que não estão cadastrados"`
	Fornecedores    bool `json:"fornecedores" doc:"Cadastrar como fornecedor o destinatário de uma devolução de compra"`
	Transportadoras bool `json:"transportadoras" doc:"Cadastrar as transportadoras que não estão cadastradas"`
}

type ImportacaoArquivo struct {
	Arquivo  string     `json:"arquivo"`
	Status   string     `json:"status" enum:"importada,duplicada,cadastros,erro"`
	Mensagem string     `json:"mensagem"`
	NotaID   *uuid.UUID `json:"nota_id"`
	Numero   int64      `json:"numero"`
	Chave    string     `json:"chave"`
	Criados  []string   `json:"criados" doc:"Cadastros criados a partir do XML"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`
}

type ImportacaoResultado struct {
	Arquivos   int                 `json:"arquivos"`
	Importadas int                 `json:"importadas"`
	Duplicadas int                 `json:"duplicadas"`
	Erros      int                 `json:"erros"`
	Detalhes   []ImportacaoArquivo `json:"detalhes"`
}

const (
	MaxArquivosXML = 50
	MaxTamanhoXML  = 5 << 20
)

func validarArquivos(arqs []ArquivoXML) error {
	if len(arqs) == 0 {
		return apperr.InvalidMsg("Envie ao menos um arquivo .xml.")
	}
	if len(arqs) > MaxArquivosXML {
		return apperr.InvalidMsg(fmt.Sprintf("Envie até %d arquivos por vez.", MaxArquivosXML))
	}
	return nil
}

func (s *Service) ImportarXML(ctx context.Context, arqs []ArquivoXML, op ImportacaoOpcoes) (ImportacaoResultado, error) {
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		return ImportacaoResultado{}, err
	}
	if err := validarArquivos(arqs); err != nil {
		return ImportacaoResultado{}, err
	}
	res := ImportacaoResultado{Arquivos: len(arqs), Detalhes: []ImportacaoArquivo{}}
	for _, a := range arqs {
		r := s.importarUm(ctx, a, op)
		switch r.Status {
		case "importada", "cadastros":
			res.Importadas++
		case "duplicada":
			res.Duplicadas++
		default:
			res.Erros++
		}
		res.Detalhes = append(res.Detalhes, r)
	}
	return res, nil
}

func (s *Service) importarUm(ctx context.Context, a ArquivoXML, op ImportacaoOpcoes) ImportacaoArquivo {
	r := ImportacaoArquivo{Arquivo: a.Nome, Status: "erro", Criados: []string{}}
	erro := func(msg string) ImportacaoArquivo { r.Mensagem = msg; return r }
	if len(a.Conteudo) > MaxTamanhoXML {
		return erro("O arquivo excede 5 MB.")
	}
	l, err := lerNFeXML(a.Conteudo)
	if err != nil {
		return erro(msgErro(err))
	}
	r.Chave = l.chave
	r.VerificacaoXML = sefaz.VerificarNFeRecebida(a.Conteudo)
	inf := l.nfe.InfNFe
	if !l.autorizada() {
		return erro(mensagemSemProtocolo)
	}
	if l.ide.Mod != NFe && l.ide.Mod != NFCe {
		return erro("Modelo de nota não suportado: " + strconv.Itoa(l.ide.Mod) + ".")
	}
	emitDoc := br.Doc(inf.Emit.CNPJ + inf.Emit.CPF)
	var loja uuid.UUID
	var numeroExistente *int64
	ambiente := 2
	if l.ide.TpAmb == 1 {
		ambiente = 1
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if e := tx.QueryRow(ctx, `SELECT numero FROM notas_fiscais WHERE chave = $1 AND ambiente=$2 AND deleted_at IS NULL`, l.chave, ambiente).Scan(&numeroExistente); e != nil && e != pgx.ErrNoRows {
			return e
		}
		if numeroExistente != nil {
			return nil
		}
		e := tx.QueryRow(ctx, `SELECT id FROM lojas WHERE cnpj = $1 ORDER BY ativo DESC LIMIT 1`, emitDoc).Scan(&loja)
		if e == pgx.ErrNoRows {
			return apperr.InvalidMsg("Esta nota não foi emitida por nenhuma das suas lojas (CNPJ do emitente: " + br.FormatDoc(emitDoc) + "). Notas de fornecedores são registradas em Compras › Notas de compras.")
		}
		return e
	})
	if err != nil {
		return erro(msgErro(err))
	}
	if numeroExistente != nil {
		r.Status, r.Numero = "duplicada", *numeroExistente
		r.Mensagem = fmt.Sprintf("Esta nota já está na lista (nº %d).", *numeroExistente)
		return r
	}

	nota, perfis, err := s.notaDoXML(ctx, l, loja, a.Conteudo)
	if err != nil {
		return erro(msgErro(err))
	}
	_ = perfis

	// Cadastros criados a partir do XML (o que falhar vira aviso; a nota segue).
	avisos := []string{}
	if nota.Destinatario != nil && nota.Destinatario.Documento != "" && (op.Clientes || op.Fornecedores) {
		devolucao := l.ide.FinNFe == 4
		papel := cadastros.Cliente
		quer := op.Clientes
		if devolucao && op.Fornecedores {
			papel, quer = cadastros.Fornecedor, true
		}
		if quer {
			id, criado, err := s.garantirPessoa(ctx, papel, *nota.Destinatario)
			if err != nil {
				avisos = append(avisos, "Destinatário não cadastrado: "+msgErro(err))
			} else {
				nota.Destinatario.PessoaID = id
				if criado {
					r.Criados = append(r.Criados, string(papel)+": "+nota.Destinatario.Nome)
				}
			}
		}
	}
	if op.Transportadoras && nota.Transporte.Documento != "" {
		_, criado, err := s.garantirPessoa(ctx, cadastros.Transportadora, NotaDestinatario{Documento: nota.Transporte.Documento, Nome: nota.Transporte.Nome, IE: nota.Transporte.IE, UF: nota.Transporte.UF, Cidade: nota.Transporte.Cidade})
		if err != nil {
			avisos = append(avisos, "Transportadora não cadastrada: "+msgErro(err))
		} else if criado {
			r.Criados = append(r.Criados, "transportadora: "+nota.Transporte.Nome)
		}
	}
	for i := range nota.Itens {
		it := &nota.Itens[i]
		id, criado, err := s.garantirProduto(ctx, loja, *it, op.Produtos)
		if err != nil {
			avisos = append(avisos, fmt.Sprintf("Item %d (%s) não cadastrado: %s", it.Ordem, it.Descricao, msgErro(err)))
			continue
		}
		it.ItemID = id
		if criado {
			r.Criados = append(r.Criados, "produto: "+it.Descricao)
		}
	}
	if !op.Notas {
		r.Status = "cadastros"
		r.Mensagem = "Somente os cadastros foram criados (a opção Notas fiscais estava desativada)."
		if len(avisos) > 0 { // sem a nota, o aviso é o único jeito de saber que um cadastro não foi criado
			r.Mensagem += " " + strings.Join(avisos, " ")
		}
		return r
	}

	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		nota.ID = uuid.Must(uuid.NewV7())
		if err := s.inserirNota(ctx, tx, nota); err != nil {
			return err
		}
		xmlTexto := string(a.Conteudo)
		if _, err := tx.Exec(ctx, `UPDATE notas_fiscais SET chave = $2, protocolo = $3, autorizada_em = $4, xml = $5, verificacao_xml = $6 WHERE id = $1`,
			nota.ID, l.chave, l.protocolo, num.TempoOuNil(l.recebida), xmlTexto, r.VerificacaoXML); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "nota_fiscal", nota.ID, "importada", map[string]any{"arquivo": a.Nome, "chave": l.chave})
	})
	if err != nil {
		r.Mensagem = msgErro(db.ConflitoEmCampo(err, "chave", "Esta nota já está na lista."))
		return r
	}
	r.Status, r.NotaID, r.Numero = "importada", &nota.ID, nota.Numero
	r.Mensagem = "Nota importada."
	if len(avisos) > 0 {
		r.Mensagem += " " + strings.Join(avisos, " ")
	}
	return r
}

func msgErro(err error) string {
	if e, ok := apperr.As(err); ok {
		if len(e.Fields) > 0 {
			var partes []string
			for _, m := range e.Fields {
				partes = append(partes, m)
			}
			return e.Msg + " " + strings.Join(partes, " ")
		}
		return e.Msg
	}
	return "Não foi possível processar este arquivo."
}

// notaDoXML monta a NotaFiscal (autorizada, importada) a partir do XML; não grava.
func (s *Service) notaDoXML(ctx context.Context, l nfeLida, loja uuid.UUID, conteudo []byte) (NotaFiscal, struct{}, error) {
	inf := l.nfe.InfNFe
	n := NotaFiscal{LojaID: loja, Modelo: l.ide.Mod, Serie: l.ide.Serie, Numero: l.ide.NNF, Origem: "importada", Status: "autorizada", Ambiente: l.ide.TpAmb,
		NaturezaNome: inf.Ide.NatOp, TipoOperacao: l.ide.TpNF, Finalidade: l.ide.FinNFe, ConsumidorFinal: l.ide.Final == 1, Presenca: l.ide.Pres, FormaEmissao: 1,
		Destino: l.ide.IdDest, Itens: []NotaItem{}, Pagamentos: []NotaPagamento{}, NFeReferenciadas: []string{}, Avisos: []string{}}
	if n.Finalidade == 0 {
		n.Finalidade = 1
	}
	if n.Destino < 1 || n.Destino > 3 {
		n.Destino = 1
	}
	if n.Ambiente != 1 {
		n.Ambiente = 2
	}
	emi := inf.Ide.DhEmi
	if emi == "" {
		emi = inf.Ide.DEmi
	}
	n.Emissao = num.DataHora(apperr.Fields{}, "emissao", emi, time.Now())
	if l.ide.NNF <= 0 {
		return n, struct{}{}, apperr.InvalidMsg("O XML não tem o número da nota.")
	}
	for _, r := range inf.Ide.NFref {
		if len(br.Doc(r.RefNFe)) == 44 {
			n.NFeReferenciadas = append(n.NFeReferenciadas, br.Doc(r.RefNFe))
		}
	}
	d := inf.Dest
	if doc := br.Doc(d.CNPJ + d.CPF); doc != "" || d.XNome != "" {
		pais := d.End.XPais
		if pais == "" {
			pais = "Brasil"
		}
		dd := &NotaDestinatario{Documento: br.Doc(d.CNPJ + d.CPF), Nome: d.XNome, IndicadorIE: l.ide.IndIE, IE: d.IE, Suframa: d.ISUF, IM: d.IM, CEP: d.End.CEP, Logradouro: d.End.Lgr,
			Numero: d.End.Nro, Complemento: d.End.Cpl, Bairro: d.End.Bairro, Cidade: d.End.XMun, CodigoMunicipio: d.End.CMun, UF: d.End.UF, Pais: pais, Telefone: d.End.Fone, Email: d.Email}
		switch len(dd.Documento) {
		case 11:
			dd.TipoDocumento = "CPF"
		case 14:
			dd.TipoDocumento = "CNPJ"
		}
		n.Destinatario = dd
	}
	tr := NotaTransporte{Modalidade: l.ide.ModFrete, Documento: br.Doc(inf.Transp.Transporta.CNPJ + inf.Transp.Transporta.CPF), Nome: inf.Transp.Transporta.XNome,
		IE: inf.Transp.Transporta.IE, Endereco: inf.Transp.Transporta.XEnder, Cidade: inf.Transp.Transporta.XMun, UF: inf.Transp.Transporta.UF}
	if len(inf.Transp.Vol) > 0 {
		v := inf.Transp.Vol[0]
		tr.Volume = NotaVolume{Quantidade: v.QVol, Especie: v.Esp, Marca: v.Marca, Numeracao: v.NVol, PesoLiquido: v.PesoL, PesoBruto: v.PesoB}
	}
	n.Transporte = tr
	for _, p := range inf.Pag.Det {
		n.Pagamentos = append(n.Pagamentos, NotaPagamento{Meio: p.TPag, Valor: num.S2(num.DecOuZero(p.VPag)), Autorizacao: p.Card.CAut})
	}
	if len(n.Pagamentos) > 0 && num.DecOuZero(inf.Pag.VTroco).IsPositive() {
		n.Pagamentos[0].Troco = num.S2(num.DecOuZero(inf.Pag.VTroco))
	}
	n.InfoComplementar, n.InfoFisco = strings.TrimSpace(inf.InfAdic.InfCpl), strings.TrimSpace(inf.InfAdic.InfAdFisc)
	for i, dt := range inf.Det {
		p := dt.Prod
		ean := p.CEAN
		if strings.EqualFold(ean, "SEM GTIN") {
			ean = ""
		}
		imp := impostosDoXML(dt.Imposto)
		q, vu, vp := num.DecOuZero(p.QCom), num.DecOuZero(p.VUnCom), num.DecOuZero(p.VProd)
		if !q.IsPositive() {
			return n, struct{}{}, apperr.InvalidMsg(fmt.Sprintf("O item %d do XML tem quantidade inválida.", i+1))
		}
		n.Itens = append(n.Itens, NotaItem{DFeReferenciado: dt.DFeReferenciado, Ordem: i + 1, Codigo: p.CProd, EAN: ean, Descricao: p.XProd, NCM: p.NCM, CEST: p.CEST, CFOP: p.CFOP, Unidade: strings.ToUpper(p.UCom), Origem: imp.ICMS.Origem,
			Quantidade: q.String(), ValorUnit: vu.String(), Desconto: num.S2(num.DecOuZero(p.VDesc)), Frete: num.S2(num.DecOuZero(p.VFrete)), Seguro: num.S2(num.DecOuZero(p.VSeg)), Outras: num.S2(num.DecOuZero(p.VOutro)), Subtotal: num.S2(vp), Impostos: imp})
	}
	t := inf.Total.ICMSTot
	n.Totais = NotaTotais{Produtos: num.S2(num.DecOuZero(t.VProd)), Frete: num.S2(num.DecOuZero(t.VFrete)), Seguro: num.S2(num.DecOuZero(t.VSeg)), Desconto: num.S2(num.DecOuZero(t.VDesc)), Outras: num.S2(num.DecOuZero(t.VOutro)), BaseICMS: num.S2(num.DecOuZero(t.VBC)),
		ICMS: num.S2(num.DecOuZero(t.VICMS)), BaseST: num.S2(num.DecOuZero(t.VBCST)), ST: num.S2(num.DecOuZero(t.VST)), IPI: num.S2(num.DecOuZero(t.VIPI)), PIS: num.S2(num.DecOuZero(t.VPIS)), COFINS: num.S2(num.DecOuZero(t.VCOFINS)), Tributos: num.S2(num.DecOuZero(t.VTotTrib)), Total: num.S2(num.DecOuZero(t.VNF))}
	n.Chave, n.Protocolo = l.chave, l.protocolo
	n.Editavel = false
	return n, struct{}{}, nil
}

// preferidaDoDocumento escolhe um cadastro quando há mais de um com o mesmo documento: o ativo e, entre os ativos, o mais antigo.
const preferidaDoDocumento = ` AND deleted_at IS NULL ORDER BY ativo DESC, codigo LIMIT 1`

// garantirPessoa acha o cadastro pelo documento ou cria um novo; criado diz se foi criado agora.
func (s *Service) garantirPessoa(ctx context.Context, papel cadastros.Papel, d NotaDestinatario) (*uuid.UUID, bool, error) {
	doc := br.Doc(d.Documento)
	if doc == "" {
		return nil, false, apperr.InvalidMsg("sem documento")
	}
	var id uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = $1 AND documento = $2`+preferidaDoDocumento, string(papel), doc).Scan(&id)
	})
	if err == nil {
		return &id, false, nil
	}
	if e, ok := apperr.As(err); !ok || e.Kind != apperr.KindNotFound {
		return nil, false, err
	}
	tipo := "PJ"
	if len(doc) == 11 {
		tipo = "PF"
	}
	nome := strings.TrimSpace(d.Nome)
	if nome == "" {
		nome = doc
	}
	in := cadastros.PessoaInput{TipoPessoa: tipo, Nome: nome, Documento: doc, IE: d.IE, Email: d.Email, Telefone: d.Telefone, Pais: "Brasil"}
	if tipo == "PJ" {
		in.RazaoSocial = nome
		tc := 9
		if d.IE != "" && !strings.EqualFold(d.IE, "ISENTO") {
			tc = 1
		} else if strings.EqualFold(d.IE, "ISENTO") {
			tc = 2
			in.IE = ""
			in.IEIsento = true
		}
		in.TipoContribuinte = &tc
	}
	if d.Logradouro != "" || d.UF != "" {
		in.Enderecos = []cadastros.Endereco{{Principal: true, CEP: d.CEP, Logradouro: d.Logradouro, Numero: d.Numero, Complemento: d.Complemento, Bairro: d.Bairro, Cidade: d.Cidade, UF: d.UF}}
	}
	// tudo vem do XML (xNome até 60, fone, nro a 60 caracteres): corta no teto do cadastro em vez de recusar a pessoa (SEG-35, SEG-36)
	in = cadastros.AjustarPessoaExterna(in)
	p, err := s.cad.Criar(ctx, papel, in)
	if err != nil {
		return nil, false, err
	}
	return &p.ID, true, nil
}

// GarantirPessoa devolve o cadastro (papel e documento) e cria o que faltar; o booleano diz se foi criado agora. Usada também pela
// importação de NFS-e, que cadastra o tomador de uma nota emitida em outro sistema.
func (s *Service) GarantirPessoa(ctx context.Context, papel cadastros.Papel, d NotaDestinatario) (*uuid.UUID, bool, error) {
	return s.garantirPessoa(ctx, papel, d)
}

// garantirProduto liga o item da nota ao cadastro (por código ou código de barras) e, se pedido, cria o que faltar.
func (s *Service) garantirProduto(ctx context.Context, loja uuid.UUID, it NotaItem, criar bool) (*uuid.UUID, bool, error) {
	var id uuid.UUID
	var tabela *uuid.UUID
	var unidade *uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT id FROM itens WHERE deleted_at IS NULL AND NOT possui_variacoes AND tipo = 'produto'
			AND (codigo = $1 OR ($2 <> '' AND codigo_barras = $2)) ORDER BY (codigo = $1) DESC LIMIT 1`, it.Codigo, it.EAN).Scan(&id)
		if e == nil {
			return nil
		}
		if e != pgx.ErrNoRows {
			return e
		}
		var t uuid.UUID
		if e := tx.QueryRow(ctx, `SELECT id FROM tabelas_preco WHERE padrao LIMIT 1`).Scan(&t); e == nil {
			tabela = &t
		}
		var u uuid.UUID
		if e := tx.QueryRow(ctx, `SELECT id FROM unidades WHERE upper(sigla) = $1 LIMIT 1`, it.Unidade).Scan(&u); e == nil {
			unidade = &u
		}
		return pgx.ErrNoRows
	})
	if err == nil {
		return &id, false, nil
	}
	if err != pgx.ErrNoRows {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			// segue para a criação
		} else {
			return nil, false, err
		}
	}
	if !criar {
		return nil, false, nil
	}
	orig := it.Origem
	in := itens.ItemInput{Nome: it.Descricao, Codigo: it.Codigo, CodigoBarras: it.EAN, UnidadeID: unidade, NCM: it.NCM, CEST: it.CEST, Origem: &orig,
		Custo: "0", Lojas: []itens.EstoqueLoja{{LojaID: loja}}}
	if tabela != nil {
		v := num.DecOuZero(it.ValorUnit).StringFixed(2)
		in.Precos = []itens.PrecoInput{{TabelaID: *tabela, Valor: &v}}
	}
	p, err := s.itens.Criar(ctx, itens.Produto, in)
	if err != nil {
		return nil, false, err
	}
	return &p.ID, true, nil
}

// ---------- Notas de compras (XML de fornecedores) ----------

type NotaCompra struct {
	ID                    uuid.UUID  `json:"id"`
	LojaID                uuid.UUID  `json:"loja_id"`
	LojaNome              string     `json:"loja_nome"`
	Tipo                  string     `json:"tipo" enum:"nfe,nfse"`
	Chave                 string     `json:"chave"`
	Numero                string     `json:"numero"`
	Serie                 string     `json:"serie"`
	Emissao               string     `json:"emissao" doc:"AAAA-MM-DD"`
	FornecedorID          *uuid.UUID `json:"fornecedor_id"`
	FornecedorNome        string     `json:"fornecedor_nome"`
	FornecedorDocumento   string     `json:"fornecedor_documento" sensivel:"pessoal"`
	ValorTotal            string     `json:"valor_total" sensivel:"custo"`
	Situacao              string     `json:"situacao" enum:"recebida,ciencia,confirmada,desconhecida,nao_realizada" doc:"Da manifestação do destinatário; recebida = ainda sem manifestação"`
	Manifestacao          string     `json:"manifestacao" enum:"ciencia,confirmacao,desconhecimento,nao_realizada,"`
	Justificativa         string     `json:"manifestacao_justificativa"`
	ManifestadaEm         *time.Time `json:"manifestada_em"`
	ManifestacaoProtocolo string     `json:"manifestacao_protocolo"`
	ManifestacaoEnviada   bool       `json:"manifestacao_enviada" doc:"Evento confirmado pelo Ambiente Nacional"`
	CompraID              *uuid.UUID `json:"compra_id" doc:"Compra que já usa esta chave"`
	CompraNumero          *int64     `json:"compra_numero"`
	ContaPagarID          *uuid.UUID `json:"conta_pagar_id" doc:"NFS-e recebida: conta a pagar lançada a partir da nota (vazio se ainda não lançou ou se a conta foi excluída)"`
	ContaPagarNumero      *int64     `json:"conta_pagar_numero"`
	CriadoEm              time.Time  `json:"criado_em"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`
}

type FiltroNotasCompras struct {
	Q          string `query:"q" doc:"Chave, número ou fornecedor"`
	LojaID     string `query:"loja_id" doc:"Padrão: loja atual"`
	Chave      string `query:"chave"`
	Fornecedor string `query:"fornecedor" doc:"Nome ou documento do fornecedor"`
	PessoaID   string `query:"fornecedor_id" doc:"Só as notas deste fornecedor cadastrado"`
	Tipo       string `query:"tipo" enum:"nfe,nfse," doc:"Vazio: todas"`
	Situacao   string `query:"situacao" enum:"recebida,ciencia,confirmada,desconhecida,nao_realizada,"`
	De         string `query:"de" doc:"Emissão inicial (AAAA-MM-DD)"`
	Ate        string `query:"ate" doc:"Emissão final (AAAA-MM-DD)"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" minimum:"1" maximum:"500"`
}

type PaginaNotasCompras struct {
	Items   []NotaCompra `json:"items"`
	Total   int          `json:"total"`
	Soma    string       `json:"soma" sensivel:"custo"`
	Page    int          `json:"page"`
	PerPage int          `json:"per_page"`
}

var situacaoManifestacao = map[string]string{"": "recebida", "ciencia": "ciencia", "confirmacao": "confirmada", "desconhecimento": "desconhecida", "nao_realizada": "nao_realizada"}

const compraCols = `c.id, c.loja_id, l.nome, c.tipo, c.chave, c.numero, c.serie, c.emissao, c.fornecedor_id, coalesce(f.nome, nullif(c.fornecedor_nome,''), c.fornecedor_documento), c.fornecedor_documento,
	c.valor_total, coalesce(c.manifestacao,''), coalesce(c.manifestacao_justificativa,''), c.manifestada_em, c.manifestacao_enviada, coalesce(c.manifestacao_protocolo,''), cp.id, cp.numero, lp.id, lp.numero, c.created_at, c.verificacao_xml`

const compraFrom = ` FROM notas_compras c JOIN lojas l ON l.id = c.loja_id LEFT JOIN pessoas f ON f.id = c.fornecedor_id
	LEFT JOIN LATERAL (SELECT id, numero FROM compras x WHERE x.nfe_chave = c.chave AND x.deleted_at IS NULL LIMIT 1) cp ON true
	LEFT JOIN LATERAL (SELECT id, numero FROM lancamentos y WHERE y.origem = 'nfse_recebida' AND y.origem_id = c.id AND y.deleted_at IS NULL ORDER BY y.parcela, y.numero LIMIT 1) lp ON true`

// exigirLojaDaNotaCompra recusa a nota de compra de uma loja a que o usuário não tem acesso (nota que não existe passa: quem chama dá o 404).
func exigirLojaDaNotaCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var loja uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT loja_id FROM notas_compras WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&loja); err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return perms.RequireLoja(ctx, tx, loja)
}

func lerCompra(r pgx.Row) (NotaCompra, error) {
	var c NotaCompra
	var em time.Time
	var v decimal.Decimal
	err := r.Scan(&c.ID, &c.LojaID, &c.LojaNome, &c.Tipo, &c.Chave, &c.Numero, &c.Serie, &em, &c.FornecedorID, &c.FornecedorNome, &c.FornecedorDocumento, &v, &c.Manifestacao,
		&c.Justificativa, &c.ManifestadaEm, &c.ManifestacaoEnviada, &c.ManifestacaoProtocolo, &c.CompraID, &c.CompraNumero, &c.ContaPagarID, &c.ContaPagarNumero, &c.CriadoEm, &c.VerificacaoXML)
	c.Emissao, c.ValorTotal, c.Situacao = em.Format("2006-01-02"), num.S2(v), situacaoManifestacao[c.Manifestacao]
	return c, err
}

func (s *Service) ListarNotasCompras(ctx context.Context, fl FiltroNotasCompras) (PaginaNotasCompras, error) {
	if err := perms.Require(ctx, "fiscal.compras.ver"); err != nil {
		return PaginaNotasCompras{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaNotasCompras{Items: []NotaCompra{}, Page: page, PerPage: per, Soma: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		cs := db.NovasCondicoes("c.deleted_at IS NULL", "c.loja_id = $1").ComArgs(loja)
		f := apperr.Fields{}
		if d := br.Doc(fl.Chave); cs.Digitado(fl.Chave, d) {
			cs.Add("c.chave LIKE ?", db.Contem(d))
		}
		// As notas buscadas na SEFAZ (manifestacao.go) entram sem fornecedor_id: essas casam pelo documento do emitente, sem regravar nada.
		// Com dois cadastros do mesmo documento, a nota aparece só no que a entrada do XML usaria.
		if id, ok := db.IDFiltro(f, "fornecedor_id", fl.PessoaID); ok {
			cs.AddArgs(`(c.fornecedor_id = ?1 OR (c.fornecedor_id IS NULL AND c.fornecedor_documento =
				(SELECT a.documento FROM pessoas a WHERE a.id = ?1 AND a.documento <> '' AND a.id =
					(SELECT id FROM pessoas WHERE papel = 'fornecedor' AND documento = a.documento`+preferidaDoDocumento+`))))`, id)
		}
		if q := br.Normalize(fl.Fornecedor); q != "" {
			cs.Add("c.busca LIKE ?", db.Contem(q))
		}
		if q := br.Normalize(fl.Q); q != "" {
			cs.Add("c.busca LIKE ?", db.Contem(q))
		}
		if fl.Tipo != "" {
			cs.Add("c.tipo = ?", fl.Tipo)
		}
		db.OpcaoFiltro(f, "situacao", fl.Situacao, slices.Sorted(maps.Values(situacaoManifestacao))...)
		if fl.Situacao != "" {
			for _, k := range slices.Sorted(maps.Keys(situacaoManifestacao)) { // ordem fixa: o SQL sai sempre igual (ROB-80)
				if situacaoManifestacao[k] == fl.Situacao {
					if k == "" {
						cs.Raw("c.manifestacao IS NULL")
					} else {
						cs.Add("c.manifestacao = ?", k)
					}
				}
			}
		}
		de, ate := br.PeriodoAceito(f, fl.De, fl.Ate) // c.emissao é `date`: sem o fuso do AddPeriodoDia
		if de != "" {
			cs.Add("c.emissao >= ?::date", de)
		}
		if ate != "" {
			cs.Add("c.emissao <= ?::date", ate)
		}
		if err := f.Err(); err != nil {
			return err
		}
		w := strings.Join(cs.Onde, " AND ")
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(c.valor_total),0) FROM notas_compras c WHERE `+w, cs.Args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		limite, argsJ := j.SQLParam(cs.Proximo())
		cs.Args = append(cs.Args, argsJ...)
		// x:ok sql: w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT `+compraCols+compraFrom+` WHERE %s ORDER BY c.emissao DESC, c.created_at DESC%s`, w, limite), cs.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := lerCompra(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, c)
		}
		return rows.Err()
	})
	return out, err
}

func obterCompra(ctx context.Context, tx pgx.Tx, id uuid.UUID) (NotaCompra, error) {
	c, err := lerCompra(tx.QueryRow(ctx, `SELECT `+compraCols+compraFrom+` WHERE c.id = $1 AND c.deleted_at IS NULL`, id))
	if err == nil {
		err = perms.RequireLoja(ctx, tx, c.LojaID)
	}
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Nota de compra")
	}
	return c, err
}

func (s *Service) ObterNotaCompra(ctx context.Context, id uuid.UUID) (NotaCompra, error) {
	if err := perms.Require(ctx, "fiscal.compras.ver"); err != nil {
		return NotaCompra{}, err
	}
	var c NotaCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		c, err = obterCompra(ctx, tx, id)
		return err
	})
	return c, err
}

// XMLNotaCompra devolve o XML guardado (para baixar ou para gerar a compra pela leitura do XML).
func (s *Service) XMLNotaCompra(ctx context.Context, id uuid.UUID) ([]byte, string, error) {
	if err := perms.Require(ctx, "fiscal.compras.ver"); err != nil {
		return nil, "", err
	}
	if err := acesso.ExigirCusto(ctx); err != nil {
		return nil, "", err
	}
	var xmlTexto, chave, tipo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := exigirLojaDaNotaCompra(ctx, tx, id); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT xml, chave, tipo FROM notas_compras WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&xmlTexto, &chave, &tipo)
	})
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return nil, "", apperr.NotFound("Nota de compra")
		}
		return nil, "", err
	}
	return []byte(xmlTexto), chave + "-" + tipo + ".xml", nil
}

func (s *Service) ImportarNotasCompras(ctx context.Context, arqs []ArquivoXML) (ImportacaoResultado, error) {
	if err := perms.Require(ctx, "fiscal.compras.importar"); err != nil {
		return ImportacaoResultado{}, err
	}
	if err := validarArquivos(arqs); err != nil {
		return ImportacaoResultado{}, err
	}
	res := ImportacaoResultado{Arquivos: len(arqs), Detalhes: []ImportacaoArquivo{}}
	for _, a := range arqs {
		r, err := s.importarNotaCompra(ctx, a, false)
		if err != nil {
			r.Mensagem = msgErro(err)
		}
		switch r.Status {
		case "importada":
			res.Importadas++
		case "duplicada":
			res.Duplicadas++
		default:
			res.Erros++
		}
		res.Detalhes = append(res.Detalhes, r)
	}
	return res, nil
}

// importarNotaCompra grava uma nota de compra, idempotente pela chave por loja.
func (s *Service) importarNotaCompra(ctx context.Context, a ArquivoXML, exigirAutorizacao bool) (ImportacaoArquivo, error) {
	r := ImportacaoArquivo{Arquivo: a.Nome, Status: "erro", Criados: []string{}}
	if len(a.Conteudo) > MaxTamanhoXML {
		return r, apperr.InvalidMsg(fmt.Sprintf("O arquivo excede %d MiB.", MaxTamanhoXML>>20))
	}
	l, err := lerNFeXML(a.Conteudo)
	if err != nil {
		return r, err
	}
	if exigirAutorizacao {
		if err := l.conferirProtocolo(); err != nil {
			return r, err
		}
	}
	r.Chave = l.chave
	r.VerificacaoXML = sefaz.VerificarNFeRecebida(a.Conteudo)
	inf := l.nfe.InfNFe
	doc := br.Doc(inf.Emit.CNPJ + inf.Emit.CPF)
	emissao := inf.Ide.DhEmi
	if emissao == "" {
		emissao = inf.Ide.DEmi
	}
	dataEmi := num.DataHora(apperr.Fields{}, "emissao", emissao, time.Now())
	novo := uuid.Must(uuid.NewV7())
	var duplicada bool
	var falhaGravacao error
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja := authctx.Atual(ctx).LojaID
		var fid *uuid.UUID
		if doc != "" {
			var id uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM pessoas WHERE papel = 'fornecedor' AND documento = $1`+preferidaDoDocumento, doc).Scan(&id)
			switch {
			case err == nil:
				fid = &id
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		nome := strings.TrimSpace(inf.Emit.XNome)
		busca := br.Normalize(strings.Join([]string{nome, doc, fmt.Sprint(l.ide.NNF), l.chave}, " "))
		tag, err := tx.Exec(ctx, `INSERT INTO notas_compras (id, tenant_id, loja_id, tipo, chave, numero, serie, emissao, fornecedor_id, fornecedor_documento, fornecedor_nome, valor_total, xml, busca, created_by, verificacao_xml)
			VALUES ($1, app_tenant(), $2, 'nfe', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			ON CONFLICT (tenant_id, loja_id, chave) WHERE deleted_at IS NULL DO NOTHING`,
			novo, loja, l.chave, strconv.FormatInt(l.ide.NNF, 10), strconv.Itoa(l.ide.Serie), dataEmi.In(brt).Format("2006-01-02"), fid, doc, nome, num.DecOuZero(inf.Total.ICMSTot.VNF),
			string(a.Conteudo), busca, authctx.Atual(ctx).AtorID(), r.VerificacaoXML)
		if err != nil {
			falhaGravacao = err
			return err
		}
		duplicada = tag.RowsAffected() == 0
		if duplicada {
			return nil
		}
		falhaGravacao = audit.Log(ctx, tx, "nota_compra", novo, "importada", map[string]any{"arquivo": a.Nome, "chave": l.chave})
		return falhaGravacao
	})
	// Só o ON CONFLICT da chave de acesso sinaliza uma duplicata. Preserve erros
	// de inserção e auditoria que a camada de banco traduziria em conflito.
	if falhaGravacao != nil {
		return r, falhaGravacao
	}
	if err != nil {
		return r, err
	}
	if duplicada {
		r.Status, r.Mensagem = "duplicada", "Esta nota já está em Notas de compras."
	} else {
		r.Status, r.Mensagem, r.Numero = "importada", "Nota importada.", l.ide.NNF
		r.NotaID = &novo
	}
	return r, nil
}

type ManifestacaoInput struct {
	Tipo          string `json:"tipo" enum:"ciencia,confirmacao,desconhecimento,nao_realizada" doc:"Evento do destinatário: 210210 ciência, 210200 confirmação, 210220 desconhecimento, 210240 operação não realizada" jsonschema:"Evento do destinatário; valores: ciencia (210210), confirmacao (210200), desconhecimento (210220), nao_realizada (210240). Envie o nome, não o código"`
	Justificativa string `json:"justificativa,omitempty" required:"false" maxLength:"255" doc:"Obrigatória (15 a 255 caracteres) na operação não realizada"`
}

// ExcluirNotaCompra descarta a nota da lista (o XML sai junto; a compra já gerada não muda).
func (s *Service) ExcluirNotaCompra(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "fiscal.compras.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		// Disputa a mesma linha da reserva de manifestação. Uma exclusão não
		// pode apagar a identidade de um evento em envio ou ainda incerto.
		if err := exigirLojaDaNotaCompra(ctx, tx, id); err != nil {
			return err
		}
		var pendente *string
		if err := tx.QueryRow(ctx, `SELECT manifestacao_pendente FROM notas_compras WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&pendente); err != nil {
			return err
		}
		if pendente != nil {
			return apperr.Conflict("Esta nota tem manifestação em envio ou sem confirmação. Concilie o evento antes de descartar.")
		}
		// A NFS-e recebida que lançou conta a pagar a leva junto (conflito se a conta já foi baixada por uma pessoa).
		if _, err := financeiro.SincronizarOrigem(ctx, tx, financeiro.Origem{Origem: "nfse_recebida", ID: id, Rotulo: "A NFS-e recebida"}, false); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE notas_compras SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Nota de compra")
		}
		return audit.Log(ctx, tx, "nota_compra", id, "descartada", nil)
	})
}
