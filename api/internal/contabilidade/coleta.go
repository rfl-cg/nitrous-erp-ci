package contabilidade

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/contabilidade/sped"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfexml"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ParamsSPED é o pedido do SPED EFD ICMS/IPI.
type ContabParamsSPED struct {
	Competencia string    `json:"competencia" pattern:"^\\d{4}-\\d{2}$" jsonschema:"AAAA-MM"`
	LojaID      uuid.UUID `json:"loja_id" doc:"O SPED é por inscrição estadual: uma loja por arquivo"`
	// Inventário (bloco H)
	IncluirInventario bool   `json:"incluir_inventario,omitempty" required:"false" doc:"Bloco H. Em fevereiro, o inventário de 31/12 é a regra"`
	DataInventario    string `json:"data_inventario,omitempty" required:"false" doc:"AAAA-MM-DD; vazio = 31/12 do ano anterior (fevereiro) ou o último dia do mês"`
	MotivoInventario  string `json:"motivo_inventario,omitempty" required:"false" enum:"01,02,03,04,05,06," doc:"MOT_INV; vazio = 01 (final do período)" jsonschema:"MOT_INV do SPED. Valores: 01, 02, 03, 04, 05, 06; vazio = 01 (final do período)"`
	// E116
	VencimentoFECEP     string `json:"vencimento_fecep,omitempty" required:"false" doc:"AAAA-MM-DD do vencimento do DAE do FECEP (código de receita 2036, Bahia); vazio = o vencimento do ICMS"`
	CodReceita          string `json:"cod_receita,omitempty" required:"false" doc:"COD_REC do ICMS a recolher (código da receita da UF); obrigatório quando há imposto a recolher"`
	Vencimento          string `json:"vencimento,omitempty" required:"false" doc:"AAAA-MM-DD do vencimento do ICMS a recolher"`
	SaldoCredorAnterior string `json:"saldo_credor_anterior,omitempty" required:"false" doc:"Vazio = o saldo credor a transportar do SPED anterior gerado aqui, ou zero"`
	ItensDeSaida        bool   `json:"itens_de_saida,omitempty" required:"false" doc:"Gerar o C170 também nas saídas próprias (algumas UFs pedem)"`
	// ST (E200) e DIFAL (E300): só com a chave «Apurar DIFAL e ST» ligada na loja
	UFs     []ContabParamsUF `json:"ufs,omitempty" required:"false" maxItems:"27" doc:"Guias, inscrições de substituto e saldos por UF (ST e DIFAL); só com a apuração ligada na loja" jsonschema:"guias, inscrições de substituto e saldos por UF da ST (E200) e do DIFAL (E300); só com a apuração ligada na loja"`
	Ajustes []ContabAjusteUF `json:"ajustes,omitempty" required:"false" maxItems:"100" doc:"Ajustes da apuração da ST (E220) e do DIFAL/FCP (E311); só com a apuração ligada na loja" jsonschema:"ajustes da apuração da ST (E220) e do DIFAL/FCP (E311); só com a apuração ligada na loja"`
	// conferencia: telas que só conferem o mês e não recebem os dados por UF (vale o que o SPED do próprio mês declarou)
	conferencia bool
}

type coletado struct {
	entrada   sped.Entrada
	pendentes []sped.PendenciaSPED
	loja      string
	cnpj      string
}

type destJSON struct {
	Documento       string `json:"documento"`
	Nome            string `json:"nome"`
	IE              string `json:"ie"`
	CodigoMunicipio string `json:"codigo_municipio"`
	Logradouro      string `json:"logradouro"`
	Numero          string `json:"numero"`
	Complemento     string `json:"complemento"`
	Bairro          string `json:"bairro"`
	TipoDocumento   string `json:"tipo_documento"`
	IM              string `json:"im"`
	Suframa         string `json:"suframa"`
}

func docParticipante(d string) (cnpj, cpf string) {
	d = br.Doc(d)
	if len(d) == 11 {
		return "", d
	}
	return d, ""
}

// prazoSPED é o statement_timeout e o idle_in_transaction da coleta do SPED (ROB-23).
const prazoSPED = 5 * time.Minute

// coletar lê da empresa (na transação dela) tudo o que o arquivo precisa. Só lê.
func (s *Service) coletar(ctx context.Context, tx pgx.Tx, mes time.Time, in ContabParamsSPED, c contadorDados) (coletado, error) {
	var out coletado
	// ROB-23: a competência inteira (notas, itens, inventário) lê muito; o SPED/EFD pode passar do limite padrão de 60 s.
	if err := db.Prazo(ctx, tx, prazoSPED, prazoSPED); err != nil {
		return out, err
	}
	if err := perms.RequireLoja(ctx, tx, in.LojaID); err != nil {
		return out, err
	}
	ini, fim := mes, br.FimMes(mes)
	e := sped.Estabelecimento{}
	var crt int16
	var razao, nomeLoja, cnpjLoja string
	var difalST, blocoK bool
	err := tx.QueryRow(ctx, `SELECT l.nome, coalesce(l.razao_social, ''), coalesce(l.cnpj, ''), coalesce(f.fantasia, ''), coalesce(f.ie, ''), coalesce(f.im, ''), coalesce(f.crt, 0), coalesce(f.cep, ''),
			coalesce(f.logradouro, ''), coalesce(f.numero, ''), coalesce(f.complemento, ''), coalesce(f.bairro, ''), coalesce(f.codigo_municipio, ''), coalesce(f.uf, ''), coalesce(f.telefone, ''), coalesce(f.email, ''), coalesce(f.efd_difal_st, false), coalesce(f.efd_bloco_k, false)
		FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id = l.id WHERE l.id = $1`, in.LojaID).
		Scan(&nomeLoja, &razao, &cnpjLoja, &e.Fantasia, &e.IE, &e.IM, &crt, &e.CEP, &e.End, &e.Num, &e.Compl, &e.Bairro, &e.CodMun, &e.UF, &e.Fone, &e.Email, &difalST, &blocoK)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperr.Invalid(map[string]string{"loja_id": "Loja não encontrada."})
	}
	if err != nil {
		return out, err
	}
	e.Nome, e.CNPJ, e.CRT = strings.TrimSpace(texto.PrimeiroSemAparar(razao, nomeLoja)), br.Doc(cnpjLoja), int(crt)
	e.IE, e.CEP, e.Fone, e.CodMun = br.Digits(e.IE), br.Digits(e.CEP), br.Digits(e.Fone), br.Digits(e.CodMun)
	out.loja, out.cnpj = nomeLoja, e.CNPJ
	ct := sped.Contador{Nome: c.nome, CPF: br.Digits(c.cpf), CRC: c.crc, CNPJ: br.Doc(c.cnpj), Fone: br.Digits(c.fone), Email: c.email}
	out.entrada = sped.Entrada{Ini: ini, Fim: fim, Estab: e, Contador: ct, ItensDeSaida: in.ItensDeSaida}

	mapa, err := carregarDePara(ctx, tx)
	if err != nil {
		return out, err
	}
	out.entrada.ContaSaida, out.entrada.ContaEntrada = mapa.apoio["receita_vendas"].Cod, mapa.apoio["compras_estoque"].Cod

	partes := participantes{}
	prods := map[string]sped.Produto{}
	// ---- saídas e entradas próprias: notas_fiscais ----
	rows, err := tx.Query(ctx, `SELECT id, modelo::int, serie, numero, status, tipo_operacao::int, coalesce(chave, ''), (emissao AT TIME ZONE 'America/Sao_Paulo')::date,
			(coalesce(data_saida, emissao) AT TIME ZONE 'America/Sao_Paulo')::date, coalesce(destinatario, '{}'::jsonb), total, total_produtos, total_desconto, total_frete, total_seguro, total_outras,
			total_bc_icms, total_icms, total_bc_st, total_st, total_ipi, total_pis, total_cofins, transporte
		FROM notas_fiscais WHERE loja_id = $1 AND deleted_at IS NULL AND ambiente = 1 AND modelo IN (55, 65) AND status IN ('autorizada', 'cancelada', 'denegada')
			AND emissao >= $2::date AND emissao < $3::date + 1 ORDER BY modelo, serie, numero`, in.LojaID, ini.Format("2006-01-02"), fim.Format("2006-01-02"))
	if err != nil {
		return out, err
	}
	type linhaNota struct {
		id     uuid.UUID
		doc    sped.Documento
		dest   destJSON
		transp []byte
	}
	var notas []linhaNota
	for rows.Next() {
		var n linhaNota
		var l linhaNotaSPED
		if err := l.ler(rows, []any{&n.id}, &n.transp); err != nil {
			rows.Close()
			return out, err
		}
		n.dest, n.doc = l.dest, docDaNota(l).efd()
		d := &n.doc
		var tr struct {
			Modalidade *int `json:"modalidade"`
		}
		if err := db.DecodificarJSON(n.transp, &tr, "notas_fiscais.transporte"); err != nil {
			rows.Close()
			return out, err
		}
		if tr.Modalidade != nil {
			d.IndFrt = fmt.Sprint(*tr.Modalidade)
		}
		notas = append(notas, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, n := range notas {
		d := n.doc
		if d.Sit == "00" {
			if doc := br.Digits(n.dest.Documento); doc != "" || n.dest.Documento != "" {
				p, cod := deDestinatario(n.dest)
				partes.add(p)
				d.CodPart = cod
				if m := br.Digits(n.dest.CodigoMunicipio); len(m) >= 2 {
					d.UFNota = br.UFDeCodigo(m[:2])
				}
			}
			itens, err := s.itensDaNota(ctx, tx, n.id, e.CRT, prods)
			if err != nil {
				return out, err
			}
			d.Itens = itens
		}
		out.entrada.Docs = append(out.entrada.Docs, d)
	}
	// ---- entradas: notas recebidas com o XML ----
	rows, err = tx.Query(ctx, `SELECT chave, numero, serie, emissao, fornecedor_documento, fornecedor_nome, valor_total, xml FROM notas_compras
		WHERE loja_id = $1 AND deleted_at IS NULL AND tipo = 'nfe' AND emissao >= $2::date AND emissao <= $3::date ORDER BY emissao, chave`, in.LojaID, ini.Format("2006-01-02"), fim.Format("2006-01-02"))
	if err != nil {
		return out, err
	}
	type entradaLinha struct {
		chave, numero, serie, fdoc, fnome, xml string
		emissao                                time.Time
		total                                  decimal.Decimal
	}
	var entradas []entradaLinha
	for rows.Next() {
		var x entradaLinha
		if err := rows.Scan(&x.chave, &x.numero, &x.serie, &x.emissao, &x.fdoc, &x.fnome, &x.total, &x.xml); err != nil {
			rows.Close()
			return out, err
		}
		entradas = append(entradas, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	chaves := make([]string, 0, len(entradas))
	for _, x := range entradas {
		chaves = append(chaves, x.chave)
	}
	usoConsumo, err := linhasUsoConsumo(ctx, tx, chaves)
	if err != nil {
		return out, err
	}
	var linhasSemCredito, linhasSemItem, notasInteiras int
	var icmsSemCredito decimal.Decimal
	var difalDeUso bool
	for _, x := range entradas {
		uso := usoConsumo[x.chave]
		linhasSemItem += uso.semItem
		d := sped.Documento{Oper: "0", Emit: "1", Mod: "55", Sit: "00", Ser: strings.TrimSpace(x.serie), Num: strings.TrimSpace(x.numero), Chave: x.chave, DtDoc: x.emissao, DtES: x.emissao, VlDoc: x.total, VlMerc: x.total, IndFrt: "9"}
		var nfe *nfexml.NFe
		if strings.TrimSpace(x.xml) != "" {
			nfe, _ = lerNFe(x.xml)
		}
		var em nfexml.Emit // sem XML, só valem o documento e o nome do cadastro da compra
		if nfe != nil {
			em = nfe.InfNFe.Emit
		}
		part := deEmitente(em, x.fdoc, x.fnome)
		partes.add(part)
		d.CodPart = part.Cod
		if nfe != nil {
			t := nfe.InfNFe.Total.ICMSTot
			if t.VNF != "" {
				d.VlDoc, d.VlMerc, d.VlDesc = num.DecOuZero(t.VNF), num.DecOuZero(t.VProd), num.DecOuZero(t.VDesc)
				d.VlFrt, d.VlSeg, d.VlOut = num.DecOuZero(t.VFrete), num.DecOuZero(t.VSeg), num.DecOuZero(t.VOutro)
				d.BCICMS, d.ICMS, d.BCST, d.ST, d.IPI, d.PIS, d.Cofins = num.DecOuZero(t.VBC), num.DecOuZero(t.VICMS), num.DecOuZero(t.VBCST), num.DecOuZero(t.VST), num.DecOuZero(t.VIPI), num.DecOuZero(t.VPIS), num.DecOuZero(t.VCOFINS)
			}
			if nfe.InfNFe.Transp.ModFrete != "" {
				d.IndFrt = nfe.InfNFe.Transp.ModFrete
			}
			itens, err := s.itensDaEntrada(ctx, tx, nfe, e.CRT, prods, uso)
			if err != nil {
				return out, err
			}
			d.Itens = itens
			semCreditoNoCabecalho(&d.BCICMS, &d.ICMS, itens)
			if uso.inteira {
				notasInteiras++
			}
			for _, it := range itens {
				if it.UsoConsumo {
					linhasSemCredito, icmsSemCredito = linhasSemCredito+1, icmsSemCredito.Add(it.ICMSSemCredito)
					difalDeUso = difalDeUso || strings.HasPrefix(it.CFOP, "2")
				}
			}
		}
		out.entrada.Docs = append(out.entrada.Docs, d)
	}
	out.entrada.Participantes = append(out.entrada.Participantes, partes.lista()...)
	if linhasSemCredito > 0 {
		aviso := fmt.Sprintf("%s de uso e consumo sem crédito de ICMS (LC 87/96, art. 33, I); R$ %s destacados nas notas ficaram fora do crédito. Arquivos já gerados não mudam.",
			texto.Plural(linhasSemCredito, "linha", "linhas"), sped.Val(icmsSemCredito)) + avisoNotaInteira(notasInteiras)
		if difalDeUso {
			aviso += " Há compra de outra UF: o DIFAL de uso e consumo não é calculado (ajuste no E111, pelo PVA)."
		}
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "uso_consumo_sem_credito", Texto: aviso})
	}
	if linhasSemItem > 0 {
		out.pendentes = append(out.pendentes, avisoUsoSemItem(linhasSemItem, "ICMS"))
	}
	// ---- inventário (bloco H) ----
	if in.IncluirInventario {
		inv, avisos, err := s.inventario(ctx, tx, mes, in, prods)
		if err != nil {
			return out, err
		}
		out.entrada.Inventario = inv
		out.pendentes = append(out.pendentes, avisos...)
	}
	// ---- estoque escriturado (bloco K): só com a chave da loja; antes de juntar o 0200, que ele completa ----
	if blocoK {
		var avisos []sped.PendenciaSPED
		out.entrada.Estoque, avisos, err = estoqueEscriturado(ctx, tx, in.LojaID, fim, prods)
		if err != nil {
			return out, err
		}
		out.pendentes = append(out.pendentes, avisos...)
	}
	for _, p := range prods {
		out.entrada.Produtos = append(out.entrada.Produtos, p)
	}
	avisos, err := avisosDoFrete(ctx, tx, in.LojaID, ini, fim)
	if err != nil {
		return out, err
	}
	out.pendentes = append(out.pendentes, avisos...)
	// ---- apuração: saldo credor anterior e E116 ----
	var saldoAnt decimal.Decimal
	if v := strings.TrimSpace(in.SaldoCredorAnterior); v != "" {
		saldoAnt = num.DecOuZero(v)
	} else {
		var transportar *string
		err := tx.QueryRow(ctx, `SELECT resumo->>'saldo_credor_transportar' FROM contab_geracoes WHERE tipo = 'sped_icms_ipi' AND loja_id = $1 AND competencia = $2::date
			AND (resumo->>'bloqueantes')::int = 0 ORDER BY created_at DESC LIMIT 1`, in.LojaID, mes.AddDate(0, -1, 0).Format("2006-01-02")).Scan(&transportar)
		if err == nil && transportar != nil {
			saldoAnt = num.DecOuZero(*transportar)
		} else if errors.Is(err, pgx.ErrNoRows) || err == nil {
			out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "saldo_credor_anterior", Texto: "Não há SPED do mês anterior gerado aqui: o saldo credor anterior foi tomado como zero. Informe-o se houver."})
		} else {
			return out, err
		}
	}
	p := sped.ParamsICMS{SaldoCredorAnterior: saldoAnt, CodReceita: strings.TrimSpace(in.CodReceita)}
	if in.Vencimento != "" {
		t, ok := br.DataISO(in.Vencimento)
		if !ok {
			return out, apperr.Invalid(map[string]string{"vencimento": br.MsgDataCurta})
		}
		p.Vencimento = t
	}
	// FECEP da Bahia (Portaria SEFAZ 160/2019): soma do vFCP das saídas próprias autorizadas, que vai ao E110/E111/E116 006.
	// O DIFAL (vICMSUFDest) e o FCP (vFCPUFDest) do destino, outra UF, pertencem à apuração do E300 e o vFCPST à da ST (E200/E250): ficam fora e avisam.
	var fcpDestino decimal.Decimal
	for _, d := range out.entrada.Docs {
		if d.Oper != "1" || d.Emit != "0" || d.Sit != "00" {
			continue
		}
		for _, it := range d.Itens {
			p.FECEP = p.FECEP.Add(it.VlFCP)
			fcpDestino = fcpDestino.Add(it.VlFCPUFDest)
		}
	}
	if in.VencimentoFECEP != "" {
		t, okData := br.DataISO(in.VencimentoFECEP)
		if !okData {
			return out, apperr.Invalid(map[string]string{"vencimento_fecep": br.MsgDataCurta})
		}
		p.VencimentoFECEP = t
	}
	if p.FECEP.IsPositive() && e.UF != "BA" {
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "fcp_outra_uf", Texto: fmt.Sprintf("Há FCP próprio (R$ %s) nas saídas, mas só a escrituração do FECEP da Bahia está implementada: o valor não foi para o E110/E116. Lance o FCP conforme a legislação da UF.", sped.Val(p.FECEP))})
	}
	if p.FECEP.IsPositive() && e.UF == "BA" && p.VencimentoFECEP.IsZero() && p.Vencimento.IsZero() {
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Bloqueante, Codigo: "e116_fecep", Texto: fmt.Sprintf("Há FECEP a recolher (R$ %s, DAE 2036): informe o vencimento da guia (vencimento_fecep).", sped.Val(p.FECEP))})
	}
	// O mesmo total da conferência do contador e do relatório fiscal.
	difalDestino, err := fiscal.DIFALDoPeriodo(ctx, tx, in.LojaID, ini.Format("2006-01-02"), fim.Format("2006-01-02"))
	if err != nil {
		return out, err
	}
	if difalDestino.IsPositive() && !difalST {
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "difal_destino", Texto: fmt.Sprintf("Há DIFAL do destino (vICMSUFDest, R$ %s) nas saídas: ele vai na apuração do DIFAL (E300), que esta versão não gera.", sped.Val(difalDestino))})
	}
	if fcpDestino.IsPositive() && !difalST {
		out.pendentes = append(out.pendentes, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "fcp_destino", Texto: fmt.Sprintf("Há FCP do destino (vFCPUFDest, R$ %s) nas saídas: ele vai na apuração do DIFAL (E300), que esta versão não gera.", sped.Val(fcpDestino))})
	}
	out.entrada.ICMS = p
	if !difalST {
		return out, recusarDifalSTDesligado(in)
	}
	out.entrada.DifalST, avisos, err = apuracaoDifalST(ctx, tx, mes, in, out.entrada)
	out.pendentes = append(out.pendentes, avisos...)
	return out, err
}

type contadorDados struct{ nome, cpf, crc, cnpj, fone, email string }

func cstICMS(origem int, situacao string) (cst string, csosn bool) {
	situacao = strings.TrimSpace(situacao)
	switch len(situacao) {
	case 2:
		return fmt.Sprintf("%d%s", origem, situacao), false
	case 3: // CSOSN (Simples): vai como «outras» (90) com a origem; o contador confere
		return fmt.Sprintf("%d90", origem), true
	}
	return "", false
}

func cod2(s string) string {
	s = strings.TrimSpace(s)
	if br.DigitosExatos(s, 2) {
		return s
	}
	return ""
}

type tribJSON struct {
	ICMS struct {
		Situacao   string `json:"situacao"`
		Origem     int    `json:"origem"`
		Base       string `json:"base"`
		Aliquota   string `json:"aliquota"`
		Valor      string `json:"valor"`
		BaseST     string `json:"base_st"`
		AliquotaST string `json:"aliquota_st"`
		ValorST    string `json:"valor_st"`
		ValorFCP   string `json:"valor_fcp"`
	} `json:"icms"`
	DIFAL *struct {
		ValorDestino string `json:"valor_destino"`
		ValorFCP     string `json:"valor_fcp"`
	} `json:"difal"`
	IPI *struct {
		Situacao string `json:"situacao"`
		Base     string `json:"base"`
		Aliquota string `json:"aliquota"`
		Valor    string `json:"valor"`
	} `json:"ipi"`
	PIS    struct{ Situacao, Base, Aliquota, Valor string } `json:"pis"`
	COFINS struct{ Situacao, Base, Aliquota, Valor string } `json:"cofins"`
}

func (s *Service) itensDaNota(ctx context.Context, tx pgx.Tx, notaID uuid.UUID, crt int, prods map[string]sped.Produto) ([]sped.ItemDoc, error) {
	rows, err := tx.Query(ctx, `SELECT ordem, coalesce(nullif(codigo, ''), item_id::text, ordem::text), descricao, ean, ncm, cest, cfop, unidade, quantidade, subtotal, desconto, tributos FROM nota_itens WHERE nota_id = $1 ORDER BY ordem`, notaID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sped.ItemDoc
	for rows.Next() {
		var it sped.ItemDoc
		var descr, ean, ncm, cest string
		var tributos []byte
		var ordem int
		if err := rows.Scan(&ordem, &it.CodItem, &descr, &ean, &ncm, &cest, &it.CFOP, &it.Unid, &it.Qtd, &it.VlItem, &it.VlDesc, &tributos); err != nil {
			return nil, err
		}
		it.Num = len(out) + 1
		_ = ordem
		it.Unid = strings.ToUpper(strings.TrimSpace(it.Unid))
		var t tribJSON
		if err := db.DecodificarJSON(tributos, &t, "nota_itens.tributos"); err != nil {
			return nil, err
		}
		it.VlFCP = num.DecOuZero(t.ICMS.ValorFCP)
		if t.DIFAL != nil {
			it.VlFCPUFDest = num.DecOuZero(t.DIFAL.ValorFCP)
			it.VlICMSUFDest = num.DecOuZero(t.DIFAL.ValorDestino)
		}
		it.CST, _ = cstICMS(t.ICMS.Origem, t.ICMS.Situacao)
		it.BC, it.Aliq, it.Vl = num.DecOuZero(t.ICMS.Base), num.DecOuZero(t.ICMS.Aliquota), num.DecOuZero(t.ICMS.Valor)
		it.BCST, it.AliqST, it.VlST = num.DecOuZero(t.ICMS.BaseST), num.DecOuZero(t.ICMS.AliquotaST), num.DecOuZero(t.ICMS.ValorST)
		if strings.HasSuffix(it.CST, "20") || strings.HasSuffix(it.CST, "70") {
			if r := it.VlItem.Sub(it.VlDesc).Sub(it.BC); r.IsPositive() {
				it.RedBC = r
			}
		}
		if t.IPI != nil {
			it.CSTIPI, it.BCIPI, it.AliqIPI, it.VlIPI = cod2(t.IPI.Situacao), num.DecOuZero(t.IPI.Base), num.DecOuZero(t.IPI.Aliquota), num.DecOuZero(t.IPI.Valor)
		}
		it.CSTPIS, it.BCPIS, it.AliqPIS, it.VlPIS = cod2(t.PIS.Situacao), num.DecOuZero(t.PIS.Base), num.DecOuZero(t.PIS.Aliquota), num.DecOuZero(t.PIS.Valor)
		it.CSTCofins, it.BCCofins, it.AliqCofins, it.VlCofins = cod2(t.COFINS.Situacao), num.DecOuZero(t.COFINS.Base), num.DecOuZero(t.COFINS.Aliquota), num.DecOuZero(t.COFINS.Valor)
		if _, ok := prods[it.CodItem]; !ok {
			prods[it.CodItem] = sped.Produto{Cod: it.CodItem, Descr: descr, Barras: barras(ean), Unid: it.Unid, NCM: br.Digits(ncm), CEST: br.Digits(cest)}
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func barras(e string) string {
	e = br.Digits(e)
	if len(e) < 8 {
		return ""
	}
	return e
}

// cfopEntrada converte o CFOP de saída do fornecedor no de entrada (5 vira 1, 6 vira 2, 7 vira 3). É uma sugestão: o CFOP real é decisão
// da empresa no lançamento; por isso a geração avisa.
func cfopEntrada(c string) string {
	if len(c) != 4 {
		return ""
	}
	switch c[0] {
	case '5':
		return "1" + c[1:]
	case '6':
		return "2" + c[1:]
	case '7':
		return "3" + c[1:]
	}
	return c
}

func (s *Service) itensDaEntrada(ctx context.Context, tx pgx.Tx, nfe *nfexml.NFe, crt int, prods map[string]sped.Produto, uso usoDaNota) ([]sped.ItemDoc, error) {
	var out []sped.ItemDoc
	for i, det := range nfe.InfNFe.Det {
		p := det.Prod
		it := sped.ItemDoc{Num: i + 1, Unid: strings.ToUpper(strings.TrimSpace(p.UCom)), Qtd: num.DecOuZero(p.QCom), VlItem: num.DecOuZero(p.VProd), VlDesc: num.DecOuZero(p.VDesc), CFOP: cfopEntrada(br.Digits(p.CFOP))}
		// o item do fornecedor casa com o cadastro pelo código de barras; sem isso, entra com o código do fornecedor
		it.CodItem = "F" + strings.TrimSpace(p.CProd)
		if g := barras(p.CEAN); g != "" {
			var cod string
			err := tx.QueryRow(ctx, `SELECT codigo FROM itens WHERE codigo_barras = $1 AND deleted_at IS NULL AND codigo <> '' LIMIT 1`, g).Scan(&cod)
			if err == nil {
				it.CodItem = cod
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		ic := umGrupo(det.Imposto.ICMS)
		orig := 0
		if len(ic.Orig) == 1 {
			orig = int(ic.Orig[0] - '0')
		}
		it.CST, _ = cstICMS(orig, ic.CST)
		it.BC, it.Aliq, it.Vl = num.DecOuZero(ic.VBC), num.DecOuZero(ic.Aliq), num.DecOuZero(ic.Valor)
		it.BCST, it.AliqST, it.VlST = num.DecOuZero(ic.VBCST), num.DecOuZero(ic.AliqST), num.DecOuZero(ic.VST)
		it.VlFCPST = num.DecOuZero(ic.VFCPST)
		if ipi := umGrupo(det.Imposto.IPI); ipi.CST != "" {
			it.CSTIPI, it.BCIPI, it.AliqIPI, it.VlIPI = cod2(ipi.CST), num.DecOuZero(ipi.VBC), num.DecOuZero(ipi.Aliq), num.DecOuZero(ipi.Valor)
		}
		nItem := i + 1
		if n, err := strconv.Atoi(strings.TrimSpace(det.NItem)); err == nil {
			nItem = n
		}
		if uso.marca(nItem) {
			marcarUsoConsumo(&it, orig, ic.CST)
		}
		pis := umGrupo(det.Imposto.PIS)
		it.CSTPIS, it.BCPIS, it.AliqPIS, it.VlPIS = cod2(pis.CST), num.DecOuZero(pis.VBC), num.DecOuZero(pis.Aliq), num.DecOuZero(pis.Valor)
		cof := umGrupo(det.Imposto.COFINS)
		it.CSTCofins, it.BCCofins, it.AliqCofins, it.VlCofins = cod2(cof.CST), num.DecOuZero(cof.VBC), num.DecOuZero(cof.Aliq), num.DecOuZero(cof.Valor)
		if x, ok := prods[it.CodItem]; !ok {
			x = sped.Produto{Cod: it.CodItem, Descr: p.XProd, Barras: barras(p.CEAN), Unid: it.Unid, NCM: br.Digits(p.NCM), CEST: br.Digits(p.CEST)}
			if it.UsoConsumo {
				x.Tipo = "07"
			}
			prods[it.CodItem] = x
		} else if x.Tipo == "07" && !it.UsoConsumo {
			x.Tipo = "" // o mesmo código também é revenda: vale o tipo de maior relevância (0200, campo 07)
			prods[it.CodItem] = x
		}
		out = append(out, it)
	}
	return out, nil
}

// inventario monta o bloco H: o saldo de cada produto da loja na data (último movimento até o fim do dia; hoje, o saldo atual) e o
// custo médio atual do cadastro (não há histórico de custo por data).
func (s *Service) inventario(ctx context.Context, tx pgx.Tx, mes time.Time, in ContabParamsSPED, prods map[string]sped.Produto) (*sped.Inventario, []sped.PendenciaSPED, error) {
	data := br.FimMes(mes)
	if mes.Month() == time.February {
		data = time.Date(mes.Year()-1, 12, 31, 0, 0, 0, 0, mes.Location())
	}
	if v := strings.TrimSpace(in.DataInventario); v != "" {
		t, ok := br.DataISOEm(v, mes.Location())
		if !ok {
			return nil, nil, apperr.Invalid(map[string]string{"data_inventario": br.MsgDataCurta})
		}
		data = t
	}
	motivo := in.MotivoInventario
	if motivo == "" {
		motivo = "01"
	}
	saldos, avisos, err := saldosNaData(ctx, tx, in.LojaID, data)
	if err != nil {
		return nil, nil, err
	}
	inv := &sped.Inventario{Data: data, Motivo: motivo}
	for _, x := range saldos {
		if x.cod == "" || !x.qtd.IsPositive() {
			continue
		}
		// o excluído não se edita mais: sem custo, fica de fora com aviso em vez de travar o arquivo
		if x.excluido && !x.custo.Round(6).IsPositive() {
			avisos = append(avisos, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "inv_excluido_sem_custo", Referencia: x.cod + " " + x.nome,
				Texto: fmt.Sprintf("O produto excluído %s tinha %s em estoque em %s e está sem custo: ficou de fora do inventário (bloco H). Informe no PVA.", x.cod, sped.Qtd(x.qtd), br.DataBRDe(data))})
			continue
		}
		inv.Itens = append(inv.Itens, sped.ItemInventario{Cod: x.cod, Unid: x.unid, Qtd: x.qtd, VlUnit: x.custo.Round(6), VlItem: x.qtd.Mul(x.custo).Round(2)})
		if p, ok := prods[x.cod]; !ok {
			prods[x.cod] = x.produto()
		} else if p.Tipo == "07" {
			p.Tipo = "" // tem estoque: é mercadoria
			prods[x.cod] = p
		}
	}
	return inv, avisos, nil
}

// saldoNaData é o saldo de um produto da loja no fim do dia, com o que o 0200 precisa.
type saldoNaData struct {
	cod, nome, ean, unid, ncm, cest string
	origem                          int
	excluido                        bool // excluído depois da data: não se edita mais, então não pode travar o arquivo
	qtd, custo                      decimal.Decimal
}

func (x saldoNaData) produto() sped.Produto {
	p := sped.Produto{Cod: x.cod, Descr: x.nome, Barras: barras(x.ean), Unid: x.unid, NCM: br.Digits(x.ncm), CEST: br.Digits(x.cest), Excluido: x.excluido}
	if p.Excluido && !br.DigitosExatos(p.NCM, 8) {
		p.NCM = ""
	}
	return p
}

// saldosNaData lê o saldo diferente de zero de cada produto que movimentava estoque na loja no fim do dia (último movimento até
// lá; de hoje em diante, o saldo atual) e o custo médio atual do cadastro (não há histórico de custo por data). É a base do H010
// e do K200. Fica de fora o pai que já era grade naquele dia (o saldo é o das variações; o dele ficou congelado) e o produto
// excluído até lá. O excluído depois continua valendo na data. Um código reaproveitado depois da exclusão vira aviso, porque o
// 0200 e o K200 não aceitam o mesmo código duas vezes.
func saldosNaData(ctx context.Context, tx pgx.Tx, loja uuid.UUID, data time.Time) ([]saldoNaData, []sped.PendenciaSPED, error) {
	hoje := br.HojeEm(data.Location())
	rows, err := tx.Query(ctx, `SELECT i.codigo, i.nome, coalesce(i.codigo_barras, ''), coalesce(u.sigla, 'UN'), coalesce(i.ncm, ''), coalesce(i.cest, ''), coalesce(i.origem, 0), il.atual,
			coalesce((SELECT m.saldo_apos FROM estoque_movimentos m WHERE m.item_id = i.id AND m.loja_id = il.loja_id AND m.created_at < ($2::date + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo'
				ORDER BY m.created_at DESC LIMIT 1), 0), coalesce(nullif(i.custo_medio, 0), i.custo, 0),
			i.deleted_at IS NOT NULL
		FROM item_lojas il JOIN itens i ON i.id = il.item_id LEFT JOIN unidades u ON u.id = i.unidade_id
		WHERE il.loja_id = $1 AND i.tipo = 'produto' AND i.movimenta_estoque
			AND (i.deleted_at IS NULL OR i.deleted_at >= ($2::date + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo')
			AND NOT (i.possui_variacoes AND EXISTS (SELECT 1 FROM itens v WHERE v.pai_id = i.id AND v.created_at < ($2::date + 1)::timestamp AT TIME ZONE 'America/Sao_Paulo'))
		ORDER BY i.codigo, i.deleted_at NULLS FIRST`, loja, data.Format("2006-01-02"))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []saldoNaData
	var avisos []sped.PendenciaSPED
	for rows.Next() {
		var x saldoNaData
		var atual, saldo decimal.Decimal
		if err := rows.Scan(&x.cod, &x.nome, &x.ean, &x.unid, &x.ncm, &x.cest, &x.origem, &atual, &saldo, &x.custo, &x.excluido); err != nil {
			return nil, nil, err
		}
		x.qtd = saldo
		if !data.Before(hoje) {
			x.qtd = atual
		}
		if x.qtd.IsZero() {
			continue
		}
		if x.cod != "" && len(out) > 0 && out[len(out)-1].cod == x.cod {
			avisos = append(avisos, sped.PendenciaSPED{Gravidade: sped.Aviso, Codigo: "estoque_codigo_repetido", Referencia: x.cod + " " + x.nome,
				Texto: fmt.Sprintf("Em %s há saldo em dois produtos com o mesmo código (um deles excluído): só um entrou no estoque do arquivo. O código não pode ser reaproveitado (Guia, 0200); informe o outro no PVA.", br.DataBRDe(data))})
			continue
		}
		x.unid = strings.ToUpper(x.unid)
		out = append(out, x)
	}
	return out, avisos, rows.Err()
}
