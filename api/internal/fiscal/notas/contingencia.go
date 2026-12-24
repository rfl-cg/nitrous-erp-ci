package notas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

func (s *Service) prepararContingencia(ctx context.Context, id uuid.UUID, p preparoEmissao) (NotaFiscal, error) {
	falha := func(causa error) error { return s.falhaEnvio(ctx, id, "contingencia", causa, p.reservadoEm) }
	em, ok := p.emissor.(fiscal.EmissorContingencia)
	if !ok {
		return NotaFiscal{}, falha(fmt.Errorf("emissor sem preparação offline"))
	}
	nf := p.fn
	nf.TipoEmissao = 9
	nf.DataContingencia = time.Now().In(fusoUF(nf.UF))
	nf.JustificativaContingencia = "Falha de comunicação com o autorizador da SEFAZ"
	// Envio de 31/12 que viraria contingência já no ano seguinte: o IBS e a CBS do documento são do ano anterior e a SEFAZ os recusaria
	// com a nova data (UB56-20). A tentativa fica como está; emitir de novo consulta a SEFAZ e monta o que valer.
	if mudouDeAnoComIBSCBS(nf, nf.DataContingencia) {
		return NotaFiscal{}, falha(fmt.Errorf("o ano virou durante o envio: emita a nota de novo"))
	}
	if p.normalTransmitida && p.fn.TipoEmissao != 9 {
		// O envio normal já saiu: mesmo com a consulta dizendo "não consta", o número não volta a ser usado (manual de contingência).
		// A tentativa original fica para conciliação e o documento offline nasce com outro número.
		novoID, np, nnf, err := s.reservarSubstituta(ctx, id, p, nf)
		if err != nil {
			return NotaFiscal{}, falha(err)
		}
		id, p, nf = novoID, np, nnf
		falha = func(causa error) error { return s.falhaEnvio(ctx, id, "contingencia", causa, p.reservadoEm) }
	}
	chave, cnf, err := sefaz.GerarChave(nf)
	if err != nil {
		return NotaFiscal{}, falha(err)
	}
	nf.CodigoNumerico = cnf
	doc, err := em.PrepararOffline(ctx, nf)
	if err != nil {
		return NotaFiscal{}, falha(err)
	}
	if len(doc.XML) == 0 || doc.Chave != chave {
		return NotaFiscal{}, falha(fmt.Errorf("documento offline incompleto"))
	}
	snapshot, err := json.Marshal(nf)
	if err != nil {
		return NotaFiscal{}, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notas_fiscais SET status='rascunho', cstat=NULL, protocolo=NULL, autorizada_em=NULL, forma_emissao=9, contingencia_em=$2, contingencia_nota=$3, chave=$4, cnf=$5, xml_enviado=$6, xml=$6, simulado=$7, transmitindo_desde=NULL, emissao_incerta=true, recibo=NULL, motivo='EMITIDA EM CONTINGÊNCIA', updated_at=now() WHERE id=$1 AND chave=$8 AND transmitindo_desde=$9 AND status IN ('rascunho','rejeitada')`, id, nf.DataContingencia, snapshot, chave, cnf, string(doc.XML), doc.Simulado, p.chave, p.reservadoEm)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict("A emissão mudou durante a preparação offline. Consulte a nota.")
		}
		return audit.Log(ctx, tx, "nota_fiscal", id, "contingencia", map[string]any{"chave_anterior": p.chave, "chave": chave, "justificativa": nf.JustificativaContingencia, "causa": p.causaContingencia})
	})
	if err != nil {
		return NotaFiscal{}, err
	}
	return s.obterAposEmissao(ctx, id, NFCe)
}

type PendenteContingencia struct {
	ID              uuid.UUID  `json:"id"`
	Numero          int64      `json:"numero"`
	Token           string     `json:"token"`
	EmitidaEm       time.Time  `json:"emitida_em"`
	Prazo           *time.Time `json:"prazo,omitempty" required:"false" doc:"Prazo para autorizar a NFC-e offline; a NF-e não tem prazo"`
	Status          string     `json:"status"`
	Motivo          string     `json:"motivo"`
	DocumentoPronto bool       `json:"documento_pronto"`
	Alerta          bool       `json:"alerta" doc:"Faltam menos de 2 horas para o prazo, ou ele já passou"`
	PrazoRegra      string     `json:"prazo_regra" doc:"Regra do prazo na UF da loja, para exibir ao lado da data (vazio na NF-e, sem prazo)"`
	Duplicidade     bool       `json:"duplicidade" doc:"Tentativa normal autorizada depois de substituída: a operação tem duas notas e uma precisa ser cancelada (NFC-e: por substituição, evento 110112; NF-e: a que não acompanhou a mercadoria)"`
}

const motivoAutorizadaAposSubstituicao = "Autorizada depois da substituição: cancele por substituição (evento 110112)"

// outraNotaVigenteSQL: outra nota (s) que ainda vale em relação a n: a substituta dela ou outra da mesma venda, não cancelada, denegada nem inutilizada.
// A NFC-e avulsa não tem venda (pedido_id NULL, e NULL=NULL não é verdadeiro): ali só a substituta conta.
const outraNotaVigenteSQL = `(s.id=n.contingencia_substituta_id OR (n.pedido_id IS NOT NULL AND s.pedido_id=n.pedido_id)) AND s.modelo=n.modelo AND s.id<>n.id AND s.deleted_at IS NULL AND s.status NOT IN ('cancelada','denegada','inutilizada')`

// mesmaOperacaoNFeSQL: outra NF-e (s) ligada a n: a substituta dela ou outra da mesma venda, transferência ou devolução.
const mesmaOperacaoNFeSQL = `(s.id=n.contingencia_substituta_id OR (n.pedido_id IS NOT NULL AND s.pedido_id=n.pedido_id) OR (n.transferencia_id IS NOT NULL AND s.transferencia_id=n.transferencia_id)
	OR (n.devolucao_venda_id IS NOT NULL AND s.devolucao_venda_id=n.devolucao_venda_id) OR (n.devolucao_compra_id IS NOT NULL AND s.devolucao_compra_id=n.devolucao_compra_id))
	AND s.modelo=55 AND s.id<>n.id AND s.deleted_at IS NULL`

// Só a autorizada conta como segunda NF-e; a sem resposta pede conferência.
const (
	outraNotaAutorizadaNFeSQL  = mesmaOperacaoNFeSQL + ` AND s.status='autorizada'`
	outraNotaSemRespostaNFeSQL = mesmaOperacaoNFeSQL + ` AND s.emissao_incerta AND s.status IN ('rascunho','rejeitada')`
)

// duplicidadeSQL: tentativa normal substituída que acabou autorizada enquanto a venda tem OUTRA NFC-e vigente (a substituta ou uma
// emitida depois). Sem outra nota vigente a original é a nota da venda e não há o que conciliar. Use com a tabela aliasada como n.
const duplicidadeSQL = `(n.modelo=65 AND n.contingencia_substituta_id IS NOT NULL AND n.status='autorizada' AND EXISTS(SELECT 1 FROM notas_fiscais s WHERE ` + outraNotaVigenteSQL + `))`

// duplicidadeNFeSQL: o mesmo na NF-e, entre a tentativa normal e a nota do servidor reserva.
const duplicidadeNFeSQL = `(n.modelo=55 AND n.contingencia_substituta_id IS NOT NULL AND n.status='autorizada' AND EXISTS(SELECT 1 FROM notas_fiscais s WHERE ` + outraNotaAutorizadaNFeSQL + `))`

// notaAtivaVendaSQL: a nota (n) que conta como a da venda, da transferência ou da devolução. A NFC-e substituída só conta quando foi
// autorizada e a substituta foi cancelada. A NF-e substituída conta enquanto está autorizada ou sem conclusão: excluir ou cancelar a
// substituta não libera a origem. Uso: WHERE n.pedido_id=$1 AND n.modelo=... AND `+notaAtivaVendaSQL.
const notaAtivaVendaSQL = `n.deleted_at IS NULL AND n.status <> 'cancelada' AND (n.contingencia_substituta_id IS NULL OR (n.modelo=55 AND (n.status='autorizada' OR n.emissao_incerta)) OR (n.status='autorizada' AND EXISTS(SELECT 1 FROM notas_fiscais s WHERE s.id=n.contingencia_substituta_id AND s.status='cancelada')))`

// filaContingenciaSQL são as notas que exigem ação na loja $1. NFC-e: contingência ainda não autorizada e tentativa normal substituída
// que acabou autorizada. NF-e: tentativa normal substituída ainda sem conclusão, nota do servidor reserva sem resposta cuja tentativa
// normal está autorizada, e a duplicidade.
func filaContingenciaSQL(modelo int) string {
	if modelo == NFe {
		return `n.loja_id=$1 AND n.modelo=55 AND n.deleted_at IS NULL AND ((n.contingencia_substituta_id IS NOT NULL AND ((n.emissao_incerta AND n.status IN ('rascunho','rejeitada')) OR ` + duplicidadeNFeSQL + `))
			OR (n.emissao_incerta AND n.status IN ('rascunho','rejeitada') AND n.forma_emissao IN (6,7)
				AND EXISTS(SELECT 1 FROM notas_fiscais o WHERE o.contingencia_substituta_id=n.id AND o.status='autorizada' AND o.deleted_at IS NULL)))`
	}
	return `n.loja_id=$1 AND n.modelo=65 AND n.deleted_at IS NULL AND ((n.forma_emissao=9 AND n.status IN ('rascunho','rejeitada')) OR ` + duplicidadeSQL + `)`
}

// FiltroContingencias filtra e pagina a fila, em ordem de prazo (mais urgente primeiro).
type FiltroContingencias struct {
	Q         string `query:"q" doc:"Destinatário, CPF/CNPJ, natureza, número ou chave de acesso"`
	ClienteID string `query:"cliente_id" doc:"Id do cadastro destinatário"`
	De        string `query:"de" doc:"Emissão inicial AAAA-MM-DD"`
	Ate       string `query:"ate" doc:"Emissão final AAAA-MM-DD"`
	Situacao  string `query:"situacao" enum:"rascunho,autorizada,cancelada,rejeitada,denegada,inutilizada," doc:"Situação da nota"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" minimum:"1" maximum:"100"`
}
type FilaContingencia struct {
	Page    int                    `json:"page"`
	PerPage int                    `json:"per_page"`
	Items   []PendenteContingencia `json:"items"`
	Total   int                    `json:"total"`
}

// Contingencias é a fila de ação da NFC-e (65) ou da NF-e (55) na loja atual.
func (s *Service) Contingencias(ctx context.Context, modelo int, filtros ...FiltroContingencias) (FilaContingencia, error) {
	out := FilaContingencia{Items: []PendenteContingencia{}}
	if err := modeloValido(modelo); err != nil {
		return out, err
	}
	fila := filaContingenciaSQL(modelo)
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return out, err
	}
	page, perPage := 1, 100
	var fl FiltroContingencias
	if len(filtros) > 0 {
		fl = filtros[0]
		page = fl.Page
		perPage = fl.PerPage
		if perPage <= 0 {
			perPage = s.db.PaginaPadrao(ctx)
		}
	}
	if page < 1 {
		page = 1
	}
	if perPage < 1 || perPage > 100 {
		perPage = 100
	}
	out.Page, out.PerPage = page, perPage
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes(fila).ComArgs(authctx.Atual(ctx).LojaID)
		campos := apperr.Fields{}
		filtrosComunsDaNota(ctx, c, campos, fl.De, fl.Ate, fl.Situacao, fl.ClienteID, fl.Q)
		if err := campos.Err(); err != nil {
			return err
		}
		onde := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notas_fiscais n WHERE `+onde, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		cfgLoja, err := lerConfig(ctx, tx, authctx.Atual(ctx).LojaID, false)
		if err != nil {
			return err
		}
		limite, deslocamento := c.Param(perPage), c.Param((page-1)*perPage)
		rows, err := tx.Query(ctx, `SELECT id,numero,app_token_claro(token),coalesce(contingencia_em,emissao),status,coalesce(motivo,''),xml IS NOT NULL,status='autorizada' FROM notas_fiscais n WHERE `+onde+` ORDER BY coalesce(contingencia_em,emissao),id LIMIT `+limite+` OFFSET `+deslocamento, c.Args...) //janela:ok fila de contingência com padrão e teto próprios; fica com a conta à mão
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n PendenteContingencia
			if err := rows.Scan(&n.ID, &n.Numero, &n.Token, &n.EmitidaEm, &n.Status, &n.Motivo, &n.DocumentoPronto, &n.Duplicidade); err != nil {
				return err
			}
			if modelo == NFCe {
				prazo := prazoContingencia(n.EmitidaEm, cfgLoja.UF)
				n.Prazo = &prazo
				n.Alerta = contingenciaEmAlerta(n.Status, prazo, agora())
				n.PrazoRegra = descricaoPrazoContingencia(cfgLoja.UF)
			}
			out.Items = append(out.Items, n)
		}

		if err := rows.Err(); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(out.Items))
		for i, n := range out.Items {
			ids[i] = n.ID
		}
		tokens, err := s.links.Tokens(ctx, tx, linkpublico.Nota, ids)
		if err != nil {
			return err
		}
		for i, id := range ids {
			out.Items[i].Token = tokens[id]
		}
		return nil
	})
	return out, err
}

// Reenvio oportunista e sequencial: a próxima emissão normal autorizada tenta transmitir uma pendente da loja (a mais antiga).
func (s *Service) reenviarContingencias(ctx context.Context) {
	var id uuid.UUID
	// Só a contingência ainda por transmitir: rejeitada aguarda correção do conteúdo e a original autorizada aguarda o cancelamento por substituição.
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM notas_fiscais WHERE loja_id=$1 AND forma_emissao=9 AND status='rascunho' AND deleted_at IS NULL ORDER BY contingencia_em,id LIMIT 1`, authctx.Atual(ctx).LojaID).Scan(&id)
	})
	if err != nil {
		return
	}
	retransmitir(ctx, id, s.Emitir)
}

// retransmitir tenta emitir de novo uma contingência pendente. O reenvio é oportunista e sequencial (sem nova tentativa): se
// falhar (SEFAZ fora, certificado vencido), o erro não sobe para a emissão que o disparou, mas fica no log, para a contingência
// não vencer o prazo sem aviso. `emitir` é o Service.Emitir (um falso nos testes).
func retransmitir(ctx context.Context, id uuid.UUID, emitir func(context.Context, int, uuid.UUID) (NotaFiscal, error)) {
	if _, err := emitir(ctx, NFCe, id); err != nil {
		slog.WarnContext(ctx, "contingência: retransmissão falhou", "nota", id, "erro", err)
	}
}

// reservarSubstituta conserva a tentativa normal e reserva outro documento/numero para a mesma operação: a NFC-e offline
// (tpEmis 9) ou a NF-e do servidor reserva (6 e 7, com a data de emissão já conferida em nf).
// Apenas a substituta participa dos índices de nota ativa do pedido, da transferência e da devolução. Nenhuma venda nem estoque é
// recriado; na NF-e o financeiro já gerado pela nota avulsa passa para a substituta.
func (s *Service) reservarSubstituta(ctx context.Context, id uuid.UUID, p preparoEmissao, nf fiscal.Nota) (uuid.UUID, preparoEmissao, fiscal.Nota, error) {
	var novoID uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var desde *time.Time
		var existente *uuid.UUID
		if ehSVC(nf.TipoEmissao) {
			if err := travarOrigem(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT transmitindo_desde,contingencia_substituta_id FROM notas_fiscais WHERE id=$1 FOR UPDATE`, id).Scan(&desde, &existente); err != nil {
			return err
		}
		if ehSVC(nf.TipoEmissao) { // entre a conferência e a reserva a tentativa anterior pode ter sido autorizada
			if err := conferirCadeia(ctx, tx, id, false); err != nil {
				return err
			}
		}
		if existente != nil || desde == nil || !desde.Equal(p.reservadoEm) {
			return apperr.Conflict("A reserva mudou; consulte a tentativa normal e sua substituta.")
		}
		n := p.nota
		n.ID = uuid.Must(uuid.NewV7())
		n.Token, n.Link = "", ""
		n.Status = "rascunho"
		n.FormaEmissao = nf.TipoEmissao
		// Os vínculos só passam à substituta depois que a original sai dos índices de nota ativa.
		n.PedidoID, n.TransferenciaID = nil, nil
		n.Chave = ""
		n.Protocolo = ""
		var err error
		n.Numero, err = numeroPara(ctx, tx, p.nota.Modelo, n.LojaID, n.Serie, n.Ambiente, n.ID, nil)
		if err != nil {
			return err
		}
		// O documento offline nasce agora: dhEmi não herda a data da tentativa original nem fica antes do dhCont.
		emissao := time.Now()
		if ehSVC(nf.TipoEmissao) {
			emissao = nf.Emissao
		} else if emissao.Before(nf.DataContingencia) {
			emissao = nf.DataContingencia
		}
		nf.Emissao, n.Emissao = emissao, emissao
		if fiscal.PISCOFINSExtinto(emissao.In(fusoUF(p.cfg.UF))) { // tentativa de 31/12/2026 que vira contingência já em 2027
			nf.Emissao = emissao.In(fusoUF(p.cfg.UF))
			fiscal.TirarPISCOFINSExtintos(&nf)
			tirarPISCOFINSDaNota(&n)
		}
		nf.Numero = int(n.Numero)
		nf.CodigoNumerico = "" // novo documento, novo cNF
		chave, cnf, err := sefaz.GerarChave(nf)
		if err != nil {
			return err
		}
		nf.CodigoNumerico = cnf
		snapshot, err := json.Marshal(nf)
		if err != nil {
			return err
		}
		if err = s.inserirNota(ctx, tx, n); err != nil {
			return err
		}
		motivo := "Tentativa normal substituída por contingência: consultar e conciliar"
		if ehSVC(nf.TipoEmissao) {
			motivo = motivoSubstituidaSVC
		}
		if _, err = tx.Exec(ctx, `UPDATE notas_fiscais SET contingencia_substituta_id=$2,transmitindo_desde=NULL,emissao_incerta=true,motivo=$3 WHERE id=$1`, id, n.ID, motivo); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `UPDATE notas_fiscais SET pedido_id=$2,chave=$3,cnf=$4,contingencia_em=$5,contingencia_nota=$6,transferencia_id=$7,devolucao_venda_id=$8,devolucao_compra_id=$9,emissao_incerta=true,transmitindo_desde=clock_timestamp() WHERE id=$1 RETURNING transmitindo_desde`, n.ID, p.nota.PedidoID, chave, cnf, nf.DataContingencia, snapshot, p.nota.TransferenciaID, p.nota.DevolucaoVendaID, p.nota.DevolucaoCompraID).Scan(&p.reservadoEm); err != nil {
			return err
		}
		// O financeiro da nota avulsa acompanha a nota do servidor reserva. Na NFC-e offline fica onde sempre ficou.
		if ehSVC(nf.TipoEmissao) {
			if _, err = financeiro.TransferirOrigem(ctx, tx, "nota", id, n.ID); err != nil {
				return err
			}
		}
		if err = audit.Log(ctx, tx, "nota_fiscal", id, "substituida_por_contingencia", map[string]any{"substituta_id": n.ID, "numero_original": p.nota.Numero, "numero_substituta": n.Numero, "pedido_id": p.nota.PedidoID, "chave_original": p.chave}); err != nil {
			return err
		}
		if err = audit.Log(ctx, tx, "nota_fiscal", n.ID, "contingencia_de_tentativa_normal", map[string]any{"tentativa_id": id, "numero_original": p.nota.Numero, "pedido_id": p.nota.PedidoID}); err != nil {
			return err
		}
		n.PedidoID, n.TransferenciaID = p.nota.PedidoID, p.nota.TransferenciaID
		n.Chave = chave
		p.nota = n
		p.fn = nf
		p.chave = chave
		p.cnf = cnf
		p.xmlAssinado = nil
		p.normalTransmitida = false
		p.consultarAntes = false
		novoID = n.ID
		return nil
	})
	return novoID, p, nf, err
}

// corrigirContingencia so altera conteudo de rejeicao definitiva. Identidade e valores permanecem imutaveis.
func (s *Service) corrigirContingencia(ctx context.Context, tx pgx.Tx, anterior NotaFiscal, in NotaInput, out *NotaFiscal) error {
	if in.Numero != nil && *in.Numero != anterior.Numero {
		return apperr.InvalidMsg("A correção offline preserva número e série.")
	}
	if in.LojaID != nil && *in.LojaID != anterior.LojaID {
		return apperr.InvalidMsg("A correção não pode trocar o emitente.")
	}
	var snapshot []byte
	var xmlAnterior *string
	if err := tx.QueryRow(ctx, `SELECT contingencia_nota,coalesce(xml_enviado,xml) FROM notas_fiscais WHERE id=$1`, anterior.ID).Scan(&snapshot, &xmlAnterior); err != nil {
		return err
	}
	var original fiscal.Nota
	if err := json.Unmarshal(snapshot, &original); err != nil {
		return err
	}
	in.LojaID = &anterior.LojaID
	cortadas := cortarDescricoes(&in) // a descrição guardada pode passar do teto; o XML corta em 120 e a correção não a altera (SEG-36)
	if in.Transporte != nil {         // os pesos ficam os da emissão, mesmo que o cadastro do produto tenha mudado
		tr := *in.Transporte
		tr.Volume.PesoLiquidoItens, tr.Volume.PesoBrutoItens = "", ""
		in.Transporte = &tr
	}
	f := apperr.Fields{}
	n, _, err := s.montar(ctx, tx, NFCe, anterior.LojaID, in, f)
	if err != nil {
		return err
	}
	if err = f.Err(); err != nil {
		return err
	}
	if in.Emissao != "" && !n.Emissao.Truncate(time.Minute).Equal(anterior.Emissao.Truncate(time.Minute)) {
		return apperr.InvalidMsg("A correção offline não altera a data/hora de emissão.")
	}
	if in.DataSaida != "" {
		return apperr.InvalidMsg("NFC-e offline não permite alterar a data de saída.")
	}
	if len(n.Itens) != len(anterior.Itens) {
		return apperr.InvalidMsg("A correção não pode trocar os produtos da operação.")
	}
	for i, it := range n.Itens {
		a := anterior.Itens[i]
		if (it.ItemID == nil) != (a.ItemID == nil) || (it.ItemID != nil && *it.ItemID != *a.ItemID) {
			return apperr.InvalidMsg("A correção não pode trocar os produtos da operação.")
		}
	}
	n.ID = anterior.ID
	n.Numero = anterior.Numero
	n.Serie = anterior.Serie
	n.Emissao = anterior.Emissao
	n.DataSaida = anterior.DataSaida
	n.Ambiente = anterior.Ambiente
	n.FormaEmissao = 9
	cfg, err := lerConfig(ctx, tx, anterior.LojaID, false)
	if err != nil {
		return err
	}
	novo, probs := s.paraNotaFiscal(ctx, n, cfg, anterior.Ambiente, original.CodigoNumerico, time.Now())
	if len(probs.lista) > 0 {
		return apperr.InvalidMsg("Correção inválida: " + probs.texto())
	}
	novo.TipoEmissao = 9
	novo.Emissao = original.Emissao // o snapshot guarda a data com mais precisão que a coluna; a emissão já foi conferida acima
	novo.DataSaida = original.DataSaida
	novo.DataContingencia = original.DataContingencia
	novo.JustificativaContingencia = original.JustificativaContingencia
	novo.Emitente = original.Emitente
	novo.UF = original.UF
	novo.CodigoMunicipio = original.CodigoMunicipio
	novo.AutorizadosXML = original.AutorizadosXML
	novo.ResponsavelTecnico = original.ResponsavelTecnico
	if original.Transporte.Volume == nil && anterior.Transporte.Volume != (NotaVolume{}) { // documento offline de antes dos volumes no XML: continua sem o grupo
		novo.Transporte.Volume = nil
	}
	// A correção de conteúdo mantém o valor líquido preparado, mesmo que a opção da loja tenha mudado.
	novo.Totais.ProdutosLiquidos = original.Totais.ProdutosLiquidos
	for i := range novo.Itens {
		novo.Itens[i].ValorUnitarioLiquido = original.Itens[i].ValorUnitarioLiquido
		novo.Itens[i].ValorTotalLiquido = original.Itens[i].ValorTotalLiquido
	}
	controle := novo
	controle.Itens = append([]fiscal.Item(nil), novo.Itens...)
	for i := range controle.Itens {
		a := original.Itens[i]
		controle.Itens[i].Codigo = a.Codigo
		controle.Itens[i].EAN = a.EAN
		controle.Itens[i].Descricao = a.Descricao
		controle.Itens[i].NCM = a.NCM
		controle.Itens[i].CEST = a.CEST
		controle.Itens[i].CFOP = a.CFOP
	}
	controle.InformacoesAdicionais = original.InformacoesAdicionais
	controle.InformacoesFisco = original.InformacoesFisco
	protegido, _ := json.Marshal(controle)
	antes, _ := json.Marshal(original)
	if !bytes.Equal(protegido, antes) {
		return apperr.InvalidMsg("Correção offline não pode alterar valores, quantidades, tributos, operação, destinatário ou datas. Corrija apenas o conteúdo irregular.")
	}
	cfg.UF = original.UF
	em, err := s.emissorDaLoja(ctx, tx, cfg, NFCe, int(original.Ambiente))
	if err != nil {
		return err
	}
	offline, ok := em.(fiscal.EmissorContingencia)
	if !ok {
		return apperr.InvalidMsg("Emissor sem preparação offline.")
	}
	doc, err := offline.PrepararOffline(ctx, novo)
	if err != nil {
		return apperr.InvalidMsg("Não foi possível preparar a correção: " + err.Error())
	}
	if doc.Chave != anterior.Chave || len(doc.XML) == 0 {
		return apperr.Conflict("A correção alterou a chave original ou não gerou o documento.")
	}
	corrigido, err := json.Marshal(novo)
	if err != nil {
		return err
	}
	if err = s.gravarItens(ctx, tx, anterior.ID, n.Itens); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE notas_fiscais SET info_complementar=$2,info_fisco=$3,busca=$4,contingencia_nota=$5,xml=$6,xml_enviado=$6,status='rascunho',cstat=NULL,motivo='Conteúdo corrigido; transmissão pendente',emissao_incerta=false,recibo=NULL,updated_at=now() WHERE id=$1`, anterior.ID, n.InfoComplementar, n.InfoFisco, buscaNota(n), corrigido, string(doc.XML)); err != nil {
		return err
	}
	if err = audit.Log(ctx, tx, "nota_fiscal", anterior.ID, "contingencia_corrigida", dadosAuditoriaCorte(map[string]any{"numero": anterior.Numero, "serie": anterior.Serie, "chave": anterior.Chave, "snapshot_anterior": json.RawMessage(snapshot), "snapshot_corrigido": json.RawMessage(corrigido), "xml_anterior": xmlAnterior, "xml_corrigido": string(doc.XML)}, cortadas)); err != nil {
		return err
	}
	*out, err = s.lerNota(ctx, tx, anterior.ID, NFCe)
	return err
}

// alertaAntesDoPrazo é a antecedência do alerta de contingência pendente.
const alertaAntesDoPrazo = 2 * time.Hour

var agora = time.Now

// contingenciaEmAlerta: a nota ainda não autorizada está a menos de 2 h do prazo (ou já passou dele).
func contingenciaEmAlerta(status string, prazo, agora time.Time) bool {
	return status != "autorizada" && !agora.Before(prazo.Add(-alertaAntesDoPrazo))
}

// prazoContingencia é o limite para autorizar uma NFC-e emitida em contingência offline. Na Bahia vale o RICMS-BA, art. 107-G, II:
// «obter autorização da NFC-e até o 1º (primeiro) dia útil subsequente contado a partir de sua emissão», até o fim desse dia útil
// (feriados nacionais e da Bahia; veja br.FimDoProximoDiaUtil). Nas demais UFs segue o prazo geral de 24 horas do manual de contingência.
func prazoContingencia(emissao time.Time, uf string) time.Time {
	if regrasDaUF(uf).ContingenciaProximoDiaUtil {
		return br.FimDoProximoDiaUtil(emissao.In(br.Fuso), uf)
	}
	return emissao.Add(24 * time.Hour)
}

func descricaoPrazoContingencia(uf string) string {
	if regrasDaUF(uf).ContingenciaProximoDiaUtil {
		return "até o 1º dia útil seguinte à emissão (RICMS-BA, art. 107-G, II)"
	}
	return "até 24 horas da emissão"
}
