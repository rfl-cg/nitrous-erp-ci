package notas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// ---------- Vínculo de pagamento depois da autorização (X-37, NT 2026.006 v1.01) ----------
//
// O evento 110300 liga uma transação de pagamento (X-36) a uma NF-e ou NFC-e já autorizada; o 110001 (cancelamento de evento, NT 2025.002
// RTC §8.13) desfaz um vínculo isolado. O split payment só vale a partir de 2027: por isso o evento só sai com a chave
// `vincular_pagamento` da loja ligada. Com ela desligada nada muda na nota nem na tela (regra 11).
// Reaproveita o mecanismo dos eventos da nota: trava a nota e bloqueia a transmissão, reserva a linha («pendente») e a sequência antes de
// enviar, e, se a resposta se perder, a linha fica pendente até «Conferir com a SEFAZ» (consulta a chave e acha o evento ou o libera).

const (
	tipoVinculoPagamento      = "vinculo_pagamento"
	tipoCancelamentoVinculo   = "cancelamento_vinculo"
	maxVinculosPorNota        = 20
	motivoVinculoSemRetorno   = "Enviado à SEFAZ, sem resposta confirmada"
	cstatEventoRegistrado     = 135
	esperaLiberarVinculo      = 5 * time.Minute
	textoVinculoNaoConsta     = "A SEFAZ não tem este evento registrado (conferido pela consulta da nota). Pode enviar novamente."
	mensagemFlagVinculoOff    = "Ative «Vincular pagamento» na configuração fiscal da loja (Fiscal › Impostos e certificado › Configurações) para enviar o vínculo de pagamento. O split payment vale a partir de 2027."
	mensagemEmissorSemVinculo = "O emissor desta loja não envia o evento de vínculo de pagamento."
)

// CancelamentoVinculo é a última tentativa de cancelar (110001) um vínculo.
type CancelamentoVinculo struct {
	ID        uuid.UUID `json:"id"`
	Status    string    `json:"status" enum:"pendente,registrado,rejeitado"`
	CStat     *int      `json:"cstat"`
	Motivo    string    `json:"motivo"`
	Protocolo string    `json:"protocolo"`
	CriadoEm  time.Time `json:"criado_em"`
}

// VinculoPagamentoEvento é um evento 110300 da nota, com a transação e o cancelamento (110001) dele, se houver.
type VinculoPagamentoEvento struct {
	ID           uuid.UUID            `json:"id"`
	NotaID       uuid.UUID            `json:"nota_id"`
	Sequencia    int                  `json:"sequencia" doc:"nSeqEvento do 110300 (de 1 a 20 por nota)"`
	TransacaoID  uuid.UUID            `json:"transacao_id"`
	IDTransacao  string               `json:"id_transacao"`
	Meio         string               `json:"meio"`
	MeioNome     string               `json:"meio_nome"`
	CNPJReceb    string               `json:"cnpj_receb"`
	CNPJBasePSP  string               `json:"cnpj_base_psp"`
	Status       string               `json:"status" enum:"pendente,registrado,rejeitado" doc:"pendente: o evento foi enviado e a SEFAZ não confirmou a resposta (use conferir)"`
	CStat        *int                 `json:"cstat"`
	Motivo       string               `json:"motivo"`
	Protocolo    string               `json:"protocolo"`
	Simulado     bool                 `json:"simulado"`
	AtorNome     string               `json:"ator_nome"`
	CriadoEm     time.Time            `json:"criado_em"`
	Cancelamento *CancelamentoVinculo `json:"cancelamento,omitempty" required:"false"`
	Vigente      bool                 `json:"vigente" doc:"Registrado e sem cancelamento registrado nem em andamento"`
	PodeCancelar bool                 `json:"pode_cancelar"`
}

const colunasVinculo = `e.id, e.nota_id, e.sequencia, e.transacao_id, t.id_transacao, t.tp_meio_pgto, t.cnpj_receb, t.cnpj_base_psp, e.status, e.cstat, e.motivo, e.protocolo, e.simulado, e.ator_nome, e.created_at,
	c.id, c.status, c.cstat, c.motivo, c.protocolo, c.created_at`

const fromVinculo = ` FROM nota_eventos e JOIN fiscal_transacoes_pagamento t ON t.id = e.transacao_id
	LEFT JOIN LATERAL (SELECT c.* FROM nota_eventos c WHERE c.alvo_id = e.id AND c.tipo = 'cancelamento_vinculo'
		ORDER BY (c.status = 'registrado') DESC, (c.status = 'pendente') DESC, c.created_at DESC LIMIT 1) c ON true`

func lerVinculos(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]VinculoPagamentoEvento, error) {
	// x:ok sql: onde/where é literal com $n passado pelos chamadores do pacote (todos constantes); valor em arg
	rows, err := tx.Query(ctx, `SELECT `+colunasVinculo+fromVinculo+` WHERE e.tipo = 'vinculo_pagamento' AND `+where+` ORDER BY e.created_at DESC, e.sequencia DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VinculoPagamentoEvento{}
	for rows.Next() {
		var v VinculoPagamentoEvento
		var cid *uuid.UUID
		var cst, cmot, cprot *string
		var ccstat *int
		var cquando *time.Time
		if err := rows.Scan(&v.ID, &v.NotaID, &v.Sequencia, &v.TransacaoID, &v.IDTransacao, &v.Meio, &v.CNPJReceb, &v.CNPJBasePSP, &v.Status, &v.CStat, &v.Motivo, &v.Protocolo, &v.Simulado, &v.AtorNome, &v.CriadoEm,
			&cid, &cst, &ccstat, &cmot, &cprot, &cquando); err != nil {
			return nil, err
		}
		v.MeioNome = fiscal.MeiosVinculoPagamento[v.Meio]
		if cid != nil {
			v.Cancelamento = &CancelamentoVinculo{ID: *cid, Status: *cst, CStat: ccstat, Motivo: *cmot, Protocolo: *cprot, CriadoEm: *cquando}
		}
		semCancelamento := v.Cancelamento == nil || v.Cancelamento.Status == "rejeitado"
		v.Vigente = v.Status == "registrado" && semCancelamento
		v.PodeCancelar = v.Vigente && v.Protocolo != ""
		out = append(out, v)
	}
	return out, rows.Err()
}

// VinculosPagamento lista os eventos de vínculo (110300) da nota, do mais novo para o mais antigo.
func (s *Service) VinculosPagamento(ctx context.Context, modelo int, id uuid.UUID) ([]VinculoPagamentoEvento, error) {
	if err := modeloValido(modelo); err != nil {
		return nil, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return nil, err
	}
	var out []VinculoPagamentoEvento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.lerNota(ctx, tx, id, modelo); err != nil {
			return err
		}
		var err error
		out, err = lerVinculos(ctx, tx, "e.nota_id = $1", id)
		return err
	})
	return out, err
}

type preparoVinculo struct {
	nota     NotaFiscal
	emissor  fiscal.Emissor
	vinculo  fiscal.EmissorVinculo
	tipo     string // vinculo_pagamento ou cancelamento_vinculo
	seq      int
	eventoID uuid.UUID
	evento   fiscal.Evento
}

func (p preparoVinculo) tpEvento() string {
	if p.tipo == tipoVinculoPagamento {
		return "110300"
	}
	return "110001"
}

// travarNotaParaVinculo trava a linha da nota, exige autorizada e sem transmissão em andamento, e abre o bloqueio. Devolve a nota lida.
func (s *Service) travarNotaParaVinculo(ctx context.Context, tx pgx.Tx, modelo int, id uuid.UUID) (NotaFiscal, FiscalConfig, fiscal.Emissor, error) {
	var status string
	var desde *time.Time
	if err := tx.QueryRow(ctx, `SELECT status, transmitindo_desde FROM notas_fiscais WHERE id = $1 AND modelo = $2 AND deleted_at IS NULL FOR UPDATE`, id, modelo).Scan(&status, &desde); err != nil {
		if err == pgx.ErrNoRows {
			return NotaFiscal{}, FiscalConfig{}, nil, apperr.NotFound("Nota fiscal")
		}
		return NotaFiscal{}, FiscalConfig{}, nil, err
	}
	if desde != nil && time.Since(*desde) < tempoEnvio {
		return NotaFiscal{}, FiscalConfig{}, nil, apperr.Conflict("Há um envio desta nota à SEFAZ em andamento. Aguarde o resultado.")
	}
	nota, err := s.lerNota(ctx, tx, id, modelo)
	if err != nil {
		return NotaFiscal{}, FiscalConfig{}, nil, err
	}
	if status != "autorizada" {
		return NotaFiscal{}, FiscalConfig{}, nil, apperr.Conflict("Só uma nota autorizada pode receber este evento: ela está " + nomeStatus(status) + ".")
	}
	cfg, err := lerConfig(ctx, tx, nota.LojaID, false)
	if err != nil {
		return NotaFiscal{}, FiscalConfig{}, nil, err
	}
	em, err := s.emissorDaLoja(ctx, tx, cfg, modelo, nota.Ambiente)
	if err != nil {
		return NotaFiscal{}, FiscalConfig{}, nil, err
	}
	return nota, cfg, em, nil
}

func (s *Service) fecharReservaVinculo(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE notas_fiscais SET transmitindo_desde = now() WHERE id = $1`, id)
	return err
}

// VincularPagamento envia o evento 110300 que liga a transação de pagamento à nota já autorizada.
func (s *Service) VincularPagamento(ctx context.Context, modelo int, id, transacaoID uuid.UUID) (VinculoPagamentoEvento, error) {
	if err := modeloValido(modelo); err != nil {
		return VinculoPagamentoEvento{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.emitir"); err != nil {
		return VinculoPagamentoEvento{}, err
	}
	var p preparoVinculo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nota, cfg, em, err := s.travarNotaParaVinculo(ctx, tx, modelo, id)
		if err != nil {
			return err
		}
		if cfg.VincularPagamento == nil || !*cfg.VincularPagamento {
			return apperr.Conflict(mensagemFlagVinculoOff)
		}
		vinc, ok := em.(fiscal.EmissorVinculo)
		if !ok {
			return apperr.Conflict(mensagemEmissorSemVinculo)
		}
		// Trava a transação, como a emissão: duas tentativas simultâneas com a mesma transação se enfileiram aqui.
		var v fiscal.PagamentoVinculado
		err = tx.QueryRow(ctx, `SELECT id_transacao, tp_meio_pgto, cnpj_receb, cnpj_base_psp FROM fiscal_transacoes_pagamento WHERE id = $1 AND loja_id = $2 FOR UPDATE`, transacaoID, nota.LojaID).
			Scan(&v.IDTransacao, &v.Meio, &v.CNPJReceb, &v.CNPJBasePSP)
		if err == pgx.ErrNoRows {
			return apperr.Invalid(map[string]string{"transacao_id": "Transação de pagamento não encontrada nesta loja."})
		}
		if err != nil {
			return err
		}
		v.NPag = 1
		// As mesmas regras que a SEFAZ aplica ao evento (P26-10 = 1273, P27-10 = 1274; o autor 466 é sempre o emitente).
		if erros := fiscal.ValidarVinculosPagamento([]fiscal.PagamentoVinculado{v}); len(erros) > 0 {
			return apperr.Invalid(map[string]string{"transacao_id": erros[0]})
		}
		var jaNaNota bool
		if err := tx.QueryRow(ctx, `SELECT position('idTransacao="' || $2 || '"' in coalesce(xml, '')) > 0 FROM notas_fiscais WHERE id = $1`, id, v.IDTransacao).Scan(&jaNaNota); err != nil {
			return err
		}
		if jaNaNota {
			return apperr.Conflict("A transação " + v.IDTransacao + " já foi informada no XML autorizado desta nota (grupo YC); não precisa de evento.")
		}
		var numero int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(min(numero), 0) FROM notas_fiscais WHERE id <> $1 AND deleted_at IS NULL AND `+notaSeguraTransacao("")+` AND pagamentos @> jsonb_build_array(jsonb_build_object('transacao_id', $2::text))`,
			id, transacaoID.String()).Scan(&numero); err != nil {
			return err
		}
		if numero == 0 {
			// Vínculo vigente (registrado ou pendente, sem cancelamento registrado) em outra nota, ou nesta.
			if err := tx.QueryRow(ctx, `SELECT coalesce(min(n.numero), 0) FROM nota_eventos e JOIN notas_fiscais n ON n.id = e.nota_id
				WHERE e.tipo = 'vinculo_pagamento' AND e.transacao_id = $1 AND e.status IN ('registrado', 'pendente') AND n.deleted_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM nota_eventos c WHERE c.alvo_id = e.id AND c.tipo = 'cancelamento_vinculo' AND c.status = 'registrado')`, transacaoID).Scan(&numero); err != nil {
				return err
			}
		}
		if numero > 0 {
			return apperr.Conflict(fmt.Sprintf("A transação %s já está vinculada à nota nº %d. Cancele o vínculo dela antes de usá-la novamente.", v.IDTransacao, numero))
		}
		seq := 1
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(sequencia), 0) + 1 FROM nota_eventos WHERE nota_id = $1 AND tipo = 'vinculo_pagamento' AND status IN ('registrado', 'pendente')`, id).Scan(&seq); err != nil {
			return err
		}
		if seq > maxVinculosPorNota {
			return apperr.InvalidMsg("A nota já tem 20 eventos de vínculo de pagamento, o máximo permitido.")
		}
		eventoID := novoID()
		if _, err := tx.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, motivo, created_by, ator_nome, transacao_id)
			VALUES ($1, app_tenant(), $2, 'vinculo_pagamento', $3, $4, 'pendente', $5, $6, $7, $8)`,
			eventoID, id, seq, v.IDTransacao, motivoVinculoSemRetorno, authctx.Atual(ctx).AtorID(), authctx.Atual(ctx).Nome, transacaoID); err != nil {
			return err
		}
		if err := s.fecharReservaVinculo(ctx, tx, id); err != nil {
			return err
		}
		p = preparoVinculo{nota: nota, emissor: em, vinculo: vinc, tipo: tipoVinculoPagamento, seq: seq, eventoID: eventoID,
			evento: fiscal.Evento{Chave: nota.Chave, CNPJ: br.Doc(cfg.CNPJ), Protocolo: nota.Protocolo, Sequencia: seq, Data: time.Now().In(fusoUF(cfg.UF)), Vinculo: &v}}
		return nil
	})
	if err != nil {
		return VinculoPagamentoEvento{}, err
	}
	return s.enviarEventoVinculo(ctx, modelo, id, p)
}

// CancelarVinculoPagamento envia o 110001 que cancela um vínculo (110300) registrado, sem mexer nos demais.
func (s *Service) CancelarVinculoPagamento(ctx context.Context, modelo int, id, vinculoID uuid.UUID) (VinculoPagamentoEvento, error) {
	if err := modeloValido(modelo); err != nil {
		return VinculoPagamentoEvento{}, err
	}
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.emitir"); err != nil {
		return VinculoPagamentoEvento{}, err
	}
	var p preparoVinculo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nota, cfg, em, err := s.travarNotaParaVinculo(ctx, tx, modelo, id)
		if err != nil {
			return err
		}
		vinc, ok := em.(fiscal.EmissorVinculo)
		if !ok {
			return apperr.Conflict(mensagemEmissorSemVinculo)
		}
		var alvoSeq int
		var alvoStatus, alvoProt, idTransacao string
		err = tx.QueryRow(ctx, `SELECT e.sequencia, e.status, e.protocolo, e.texto FROM nota_eventos e WHERE e.id = $1 AND e.nota_id = $2 AND e.tipo = 'vinculo_pagamento'`, vinculoID, id).Scan(&alvoSeq, &alvoStatus, &alvoProt, &idTransacao)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Vínculo de pagamento")
		}
		if err != nil {
			return err
		}
		if alvoStatus != "registrado" || alvoProt == "" {
			return apperr.Conflict("Só um vínculo registrado na SEFAZ pode ser cancelado (este está " + map[string]string{"pendente": "sem resposta confirmada: use «Conferir com a SEFAZ»", "rejeitado": "rejeitado"}[alvoStatus] + ").")
		}
		var vivo string
		if err := tx.QueryRow(ctx, `SELECT coalesce(min(status), '') FROM nota_eventos WHERE alvo_id = $1 AND tipo = 'cancelamento_vinculo' AND status IN ('registrado', 'pendente')`, vinculoID).Scan(&vivo); err != nil {
			return err
		}
		switch vivo {
		case "registrado":
			return apperr.Conflict("Este vínculo já foi cancelado.")
		case "pendente":
			return apperr.Conflict("O cancelamento deste vínculo foi enviado e a SEFAZ não confirmou a resposta. Use «Conferir com a SEFAZ».")
		}
		eventoID := novoID()
		if _, err := tx.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status, motivo, created_by, ator_nome, alvo_id)
			VALUES ($1, app_tenant(), $2, 'cancelamento_vinculo', $3, $4, 'pendente', $5, $6, $7, $8)`,
			eventoID, id, alvoSeq, idTransacao, motivoVinculoSemRetorno, authctx.Atual(ctx).AtorID(), authctx.Atual(ctx).Nome, vinculoID); err != nil {
			return err
		}
		if err := s.fecharReservaVinculo(ctx, tx, id); err != nil {
			return err
		}
		p = preparoVinculo{nota: nota, emissor: em, vinculo: vinc, tipo: tipoCancelamentoVinculo, seq: alvoSeq, eventoID: eventoID,
			evento: fiscal.Evento{Chave: nota.Chave, CNPJ: br.Doc(cfg.CNPJ), ProtocoloEvento: alvoProt, TipoEventoAlvo: "110300", Sequencia: alvoSeq, Data: time.Now().In(fusoUF(cfg.UF))}}
		return nil
	})
	if err != nil {
		return VinculoPagamentoEvento{}, err
	}
	return s.enviarEventoVinculo(ctx, modelo, id, p)
}

// enviarEventoVinculo manda o evento reservado, reconcilia a duplicidade (573) com a consulta e grava o resultado. Se a resposta se
// perder, a linha fica «pendente» e a sequência continua reservada.
func (s *Service) enviarEventoVinculo(ctx context.Context, modelo int, id uuid.UUID, p preparoVinculo) (VinculoPagamentoEvento, error) {
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	var r fiscal.Retorno
	var err error
	if p.tipo == tipoVinculoPagamento {
		r, err = p.vinculo.VincularPagamento(cctx, p.evento)
	} else {
		r, err = p.vinculo.CancelarVinculo(cctx, p.evento)
	}
	if err != nil {
		s.liberarEvento(bg, id)
		return VinculoPagamentoEvento{}, apperr.Conflict("Não foi possível confirmar o evento com a SEFAZ: " + limpa(err.Error(), 300) + ". Ele ficou na lista como sem confirmação: use «Conferir com a SEFAZ» antes de enviar novamente.")
	}
	if r.CStat == 573 { // duplicidade: vale como registrado se a consulta mostra o evento
		if c, e := p.emissor.Consultar(cctx, p.nota.Chave); e == nil {
			disc := p.evento.ProtocoloEvento
			if p.tipo == tipoVinculoPagamento && p.evento.Vinculo != nil {
				disc = p.evento.Vinculo.IDTransacao
			}
			if prot, achou := eventoVinculoNaConsulta(c.XMLResposta, p.tpEvento(), p.seq, disc); achou {
				r = fiscal.Retorno{CStat: cstatEventoRegistrado, XMotivo: "Evento já registrado (confirmado pela consulta)", Protocolo: prot, XMLResposta: c.XMLResposta, Simulado: c.Simulado}
			}
		}
	}
	aceito := aceitoVinculo(r.CStat)
	var out VinculoPagamentoEvento
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		if err := s.registrarEvento(bg, tx, id, p.eventoID, p.tipo, p.seq, "", r, aceito, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		acao := map[string]string{tipoVinculoPagamento: "vinculo_pagamento", tipoCancelamentoVinculo: "vinculo_pagamento_cancelado"}[p.tipo]
		if !aceito {
			acao += "_recusado"
		}
		if err := audit.Log(bg, tx, "nota_fiscal", id, acao, map[string]any{"sequencia": p.seq, "cstat": r.CStat, "protocolo": r.Protocolo}); err != nil {
			return err
		}
		out, err = vinculoDoEvento(bg, tx, p)
		return err
	})
	if err != nil {
		return VinculoPagamentoEvento{}, err
	}
	if !aceito {
		return out, apperr.InvalidMsg("A SEFAZ recusou o evento de vínculo de pagamento. " + resumoCStat(r))
	}
	return out, nil
}

// vinculoDoEvento devolve o vínculo (110300) ligado à linha que acabou de ser gravada: ela mesma ou o alvo do cancelamento.
func vinculoDoEvento(ctx context.Context, tx pgx.Tx, p preparoVinculo) (VinculoPagamentoEvento, error) {
	where, arg := "e.id = $1", p.eventoID
	if p.tipo == tipoCancelamentoVinculo {
		where = "e.id = (SELECT alvo_id FROM nota_eventos WHERE id = $1)"
	}
	vs, err := lerVinculos(ctx, tx, where, arg)
	if err != nil || len(vs) == 0 {
		return VinculoPagamentoEvento{}, err
	}
	return vs[0], nil
}

// ConferirVinculoPagamento resolve um evento «pendente» (a resposta se perdeu): consulta a nota na SEFAZ e, se o evento consta, registra-o
// com o protocolo; se a nota está autorizada e o evento não consta, ele não foi registrado e a linha é liberada para novo envio.
// Aceita o id do 110300 (confere o vínculo e, se for o caso, o cancelamento pendente dele).
func (s *Service) ConferirVinculoPagamento(ctx context.Context, modelo int, id, vinculoID uuid.UUID) (VinculoPagamentoEvento, error) {
	if err := modeloValido(modelo); err != nil {
		return VinculoPagamentoEvento{}, err
	}
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.notas.emitir"); err != nil {
		return VinculoPagamentoEvento{}, err
	}
	type pendente struct {
		id        uuid.UUID
		tipo      string
		sequencia int
		disc      string // idTransacao (110300) ou protocolo do 110300 cancelado (110001)
		criado    time.Time
	}
	var pend []pendente
	var nota NotaFiscal
	var em fiscal.Emissor
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		nota, _, em, err = s.travarNotaParaVinculo(ctx, tx, modelo, id)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT e.id, e.tipo, e.sequencia, CASE WHEN e.tipo = 'vinculo_pagamento' THEN e.texto ELSE coalesce(a.protocolo, '') END, e.created_at
			FROM nota_eventos e LEFT JOIN nota_eventos a ON a.id = e.alvo_id WHERE e.nota_id = $1 AND e.status = 'pendente'
			AND ((e.tipo = 'vinculo_pagamento' AND e.id = $2) OR (e.tipo = 'cancelamento_vinculo' AND e.alvo_id = $2)) ORDER BY e.created_at`, id, vinculoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var q pendente
			if err := rows.Scan(&q.id, &q.tipo, &q.sequencia, &q.disc, &q.criado); err != nil {
				return err
			}
			pend = append(pend, q)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(pend) == 0 {
			return apperr.Conflict("Este vínculo não tem evento aguardando conferência.")
		}
		return s.fecharReservaVinculo(ctx, tx, id)
	})
	if err != nil {
		return VinculoPagamentoEvento{}, err
	}
	bg := context.WithoutCancel(ctx)
	cctx, cancel := context.WithTimeout(bg, 60*time.Second)
	defer cancel()
	c, err := em.Consultar(cctx, nota.Chave)
	// A consulta só decide quando a SEFAZ conhece a nota (autorizada, autorizada fora do prazo ou cancelada); com ela, a lista de eventos é completa.
	conclusiva := c.CStat == 100 || c.CStat == 101 || c.CStat == 150 || c.CStat == 151 || c.CStat == 155
	if err != nil || !conclusiva {
		s.liberarEvento(bg, id)
		if err != nil {
			return VinculoPagamentoEvento{}, apperr.Conflict("Não foi possível consultar a nota na SEFAZ: " + limpa(err.Error(), 300) + ". Tente novamente em instantes.")
		}
		return VinculoPagamentoEvento{}, apperr.Conflict("A consulta da nota não foi conclusiva (" + resumoCStat(c) + "). Tente novamente em instantes.")
	}
	var out VinculoPagamentoEvento
	var semResolver bool
	err = s.db.Tx(bg, func(tx pgx.Tx) error {
		resolvidos := 0
		for _, q := range pend {
			tp := map[string]string{tipoVinculoPagamento: "110300", tipoCancelamentoVinculo: "110001"}[q.tipo]
			r := fiscal.Retorno{XMotivo: textoVinculoNaoConsta, Simulado: c.Simulado}
			aceito := false
			if prot, achou := eventoVinculoNaConsulta(c.XMLResposta, tp, q.sequencia, q.disc); achou {
				r = fiscal.Retorno{CStat: cstatEventoRegistrado, XMotivo: "Evento registrado (confirmado pela consulta da nota)", Protocolo: prot, XMLResposta: c.XMLResposta, Simulado: c.Simulado}
				aceito = true
			} else if time.Since(q.criado) < esperaLiberarVinculo {
				continue // a SEFAZ pode ainda estar processando: só libera depois de alguns minutos
			}
			resolvidos++
			if err := s.registrarEvento(bg, tx, id, q.id, q.tipo, q.sequencia, "", r, aceito, nil); err != nil {
				return err
			}
			acao := "vinculo_pagamento_conferido"
			if !aceito {
				acao = "vinculo_pagamento_liberado"
			}
			if err := audit.Log(bg, tx, "nota_fiscal", id, acao, map[string]any{"tipo": tp, "sequencia": q.sequencia, "protocolo": r.Protocolo}); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(bg, `UPDATE notas_fiscais SET transmitindo_desde = NULL, updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		semResolver = resolvidos == 0
		vs, err := lerVinculos(bg, tx, "e.id = $1", vinculoID)
		if err != nil || len(vs) == 0 {
			return err
		}
		out = vs[0]
		return nil
	})
	if err != nil {
		s.liberarEvento(bg, id)
		return VinculoPagamentoEvento{}, err
	}
	if semResolver {
		return out, apperr.Conflict("A consulta ainda não mostra o evento. Aguarde: a SEFAZ pode estar processando, e só depois de 5 minutos o envio é liberado para nova tentativa.")
	}
	return out, nil
}

// aceitoVinculo: 135 (registrado e vinculado à NF-e) e 136 (registrado, mas ainda não vinculado) são eventos registrados na SEFAZ.
func aceitoVinculo(cstat int) bool { return cstat == cstatEventoRegistrado || cstat == 136 }

// eventoVinculoNaConsulta procura na consulta da nota o evento registrado do tipo e da sequência **e do mesmo conteúdo**: o 110300 tem de
// trazer o idTransacao da linha e o 110001, o protocolo do 110300 cancelado. Só tipo e sequência não bastam: uma sequência liberada e
// reaproveitada por outra transação ganharia o protocolo do evento anterior.
func eventoVinculoNaConsulta(xml []byte, tpEvento string, seq int, discriminador string) (string, bool) {
	d := etree.NewDocument()
	if discriminador == "" || len(xml) == 0 || d.ReadFromBytes(xml) != nil || d.Root() == nil {
		return "", false
	}
	txt := func(x *etree.Element, nome string) string {
		if f := x.SelectElement(nome); f != nil {
			return strings.TrimSpace(f.Text())
		}
		return ""
	}
	var achou string
	var busca func(e *etree.Element)
	busca = func(e *etree.Element) {
		if achou != "" {
			return
		}
		if e.Tag == "procEventoNFe" {
			inf, ret := e.FindElement("./evento/infEvento"), e.FindElement("./retEvento/infEvento")
			if inf == nil || ret == nil {
				return
			}
			det := inf.SelectElement("detEvento")
			if txt(inf, "tpEvento") != tpEvento || txt(inf, "nSeqEvento") != fmt.Sprint(seq) || det == nil {
				return
			}
			if cs := txt(ret, "cStat"); cs != "135" && cs != "136" {
				return
			}
			conteudo := txt(det, "nProtEvento")
			if tpEvento == "110300" {
				conteudo = ""
				if g := det.SelectElement("gPgto"); g != nil {
					conteudo = strings.TrimSpace(g.SelectAttrValue("idTransacao", ""))
				}
			}
			if conteudo == discriminador {
				achou = txt(ret, "nProt")
			}
			return
		}
		for _, c := range e.ChildElements() {
			busca(c)
		}
	}
	busca(d.Root())
	return achou, achou != ""
}
