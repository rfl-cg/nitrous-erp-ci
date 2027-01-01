package canais

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"nitrous/api/internal/platform/token"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/texto"
)

// Tópicos que o service entende. Cada conector traduz os do canal para estes (e põe em Aviso.Recurso o id EXTERNO do
// pedido ou do anúncio, não um caminho). Tópico que não é destes é gravado e ignorado.
const (
	TopicoPedidos  = "pedidos"
	TopicoAnuncios = "anuncios"
	// CV-09: perguntas dos compradores (Recurso = id da pergunta) e mensagens pós-venda (Recurso = id da mensagem avisada).
	TopicoPerguntas = "perguntas"
	TopicoMensagens = "mensagens"
	// Avisos de ciclo de vida e de privacidade (LGPD): o aplicativo foi desinstalado; apagar ou anonimizar os dados de um consumidor;
	// entregar ao lojista os dados de um consumidor; apagar os dados da loja. Os de «privacidade_» valem com a conta desconectada.
	TopicoDesinstalado  = "app_desinstalado"
	TopicoClienteRedact = "privacidade_cliente_redact"
	TopicoClienteDados  = "privacidade_cliente_dados"
	TopicoLojaRedact    = "privacidade_loja_redact"
)

func topicoPrivacidade(t string) bool { return strings.HasPrefix(t, "privacidade_") }

// TamanhoMaximoAviso limita o corpo aceito pelo receptor público.
const TamanhoMaximoAviso = 64 << 10

// ResultadoAviso diz o que o receptor fez, só para teste e métricas: o canal sempre recebe 200.
type ResultadoAviso struct {
	Gravados      int
	Repetidos     int
	Desconhecidos int
	Descartados   int // acima do teto de avisos pendentes da conta (Config.MaxAvisosFila)
}

// ReceberAviso é o receptor público. Faz o mínimo, rápido:
//  1. o conector confere o que dá para conferir (assinatura, formato): se não confere, nada é gravado;
//  2. descobre a empresa pela conta externa (função SECURITY DEFINER; é a ÚNICA leitura entre empresas, devolve só
//     empresa e conta); vendedor desconhecido é ignorado com 200, para o canal não desligar a assinatura;
//  3. grava o aviso e o corpo bruto na caixa de entrada da empresa (dedupe por conta e chave; pendentes do mesmo recurso
//     viram um; teto de pendentes por conta; limite de avisos por minuto) e responde. O corpo é esvaziado depois do tratamento.
//
// Nada do corpo é confiado: o trabalhador busca o recurso no canal com o token da conta.
func (s *Service) ReceberAviso(ctx context.Context, canal string, corpo []byte, cab http.Header) (ResultadoAviso, error) {
	var res ResultadoAviso
	cn, ok := s.reg.Obter(canal)
	if !ok {
		return res, apperr.NotFound("Canal")
	}
	if len(corpo) > TamanhoMaximoAviso {
		return res, apperr.InvalidMsg("Aviso grande demais.")
	}
	avisos, err := cn.LerAviso(corpo, cab)
	if err != nil {
		if errors.Is(err, conector.ErrAvisoInvalido) {
			return res, apperr.Unauthorized("Aviso inválido.")
		}
		return res, err
	}
	for _, a := range avisos {
		if a.ExtContaID == "" || a.Topico == "" || len(a.ExtContaID) > 100 || len(a.Topico) > 60 || len(a.Recurso) > 300 {
			continue
		}
		type alvoAviso struct{ tenant, conta uuid.UUID }
		var alvos []alvoAviso
		consulta := `SELECT o_tenant, o_conta FROM app_mkt_conta_por_ext($1, $2)`
		if topicoPrivacidade(a.Topico) {
			// o aviso de privacidade chega depois da desinstalação e vale para toda empresa que já teve a loja
			consulta = `SELECT o_tenant, o_conta FROM app_mkt_contas_por_ext_historico($1, $2)`
		}
		err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			rows, e := tx.Query(ctx, consulta, canal, a.ExtContaID)
			if e != nil {
				return e
			}
			alvos, e = pgx.CollectRows(rows, func(r pgx.CollectableRow) (alvoAviso, error) {
				var x alvoAviso
				return x, r.Scan(&x.tenant, &x.conta)
			})
			return e
		})
		if err != nil {
			return res, err
		}
		if len(alvos) == 0 {
			res.Desconhecidos++
			slog.DebugContext(ctx, "canais: aviso de vendedor desconhecido ignorado", "canal_detalhe", canal)
			continue
		}
		for _, alvo := range alvos {
			tenant, conta := alvo.tenant, alvo.conta
			// A chave vale POR CONTA (UNIQUE conta_id, chave_dedupe): o id de notificação de um vendedor não bloqueia o de outro.
			// Sem id do canal, a chave sai de canal|conta|tópico|recurso mais o minuto (o corpo não entra: variar o corpo não
			// pode furar o dedupe); os pendentes do mesmo recurso ainda são juntados pelo índice parcial de mkt_avisos.
			chave := a.ChaveDedupe
			if chave == "" {
				chave = "h:" + token.HashHex(canal + "|" + a.ExtContaID + "|" + a.Topico + "|" + a.Recurso + "|" + strconv.FormatInt(s.agora().Unix()/60, 10))[:32]
			} else if len(chave) > 200 {
				chave = "h:" + token.HashHex(chave)[:32]
			}
			if retry, permitido := s.avisosLim.Permitir(canal + "|" + a.ExtContaID); !permitido {
				return res, apperr.TooManyRequests("Avisos demais por minuto para esta conta.", retry)
			}
			var novo, cheio bool
			err = s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
				// serializa os avisos da MESMA conta: o teto e a junção dos pendentes valem mesmo com receptores em paralelo
				if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, conta.String()); e != nil {
					return e
				}
				if e := tx.QueryRow(ctx, `SELECT count(*) >= $2 FROM mkt_avisos WHERE conta_id = $1 AND estado = 'pendente'`, conta, s.cfg.MaxAvisosFila).Scan(&cheio); e != nil || cheio {
					return e
				}
				gravar := func(chave string) (bool, error) {
					tag, e := tx.Exec(ctx, `INSERT INTO mkt_avisos (id, tenant_id, conta_id, canal, ext_conta_id, topico, recurso, chave_dedupe, corpo)
					VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8) ON CONFLICT DO NOTHING`,
						uuid.Must(uuid.NewV7()), conta, canal, a.ExtContaID, a.Topico, a.Recurso, chave, corpo)
					return tag.RowsAffected() > 0, e
				}
				var e error
				if novo, e = gravar(chave); e != nil || novo || a.ChaveDedupe != "" {
					return e
				}
				// Chave de contingência já usada neste minuto: se ainda há pendente do recurso, o aviso se junta a ele (o novo
				// INSERT esbarra no índice parcial). Se o anterior já foi tratado ou está em tratamento, a mudança nova não pode
				// se perder (na Tray, pago → enviado em segundos): entra outro aviso. A enxurrada segue contida pelo pendente
				// único do recurso, pelo teto da fila e pelo limite por minuto.
				novo, e = gravar("h:" + uuid.NewString())
				return e
			})
			if err != nil {
				return res, err
			}
			switch {
			case cheio:
				res.Descartados++
				slog.WarnContext(ctx, "canais: fila de avisos da conta cheia; aviso descartado", "canal_detalhe", canal, "conta", conta, "teto", s.cfg.MaxAvisosFila)
			case novo:
				res.Gravados++
			default:
				res.Repetidos++
			}
		}
	}
	return res, nil
}

type avisoReservado struct {
	ID         uuid.UUID
	Conta      ContaRef
	Topico     string
	Recurso    string
	Tentativas int
	Corpo      []byte // só os avisos de privacidade o usam (o dado pessoal viaja no corpo); esvaziado ao fim
}

// reservarAvisos reserva os avisos vencidos de contas que não estão desconectadas, em ordem de chegada.
func (s *Service) reservarAvisos(ctx context.Context, tenant uuid.UUID) ([]avisoReservado, error) {
	var out []avisoReservado
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH escolhidos AS (
				SELECT a.id FROM mkt_avisos a JOIN mkt_contas c ON c.id = a.conta_id AND (c.situacao = 'conectada' OR a.topico LIKE 'privacidade\_%')
				WHERE (a.estado = 'pendente' AND a.proxima_em <= now()) OR (a.estado = 'reservado' AND a.reservado_ate < now())
				ORDER BY a.recebido_em LIMIT $1 FOR UPDATE OF a SKIP LOCKED
			)
			UPDATE mkt_avisos a SET estado = 'reservado', tentativas = a.tentativas + 1, reservado_ate = now() + $2::interval
			FROM escolhidos e, mkt_contas c WHERE a.id = e.id AND c.id = a.conta_id
			RETURNING a.id, a.conta_id, c.loja_id, c.canal, a.topico, a.recurso, a.tentativas, a.corpo`,
			s.cfg.LoteAvisos, fmt.Sprintf("%d milliseconds", s.cfg.Reserva.Milliseconds()))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a avisoReservado
			if err := rows.Scan(&a.ID, &a.Conta.ID, &a.Conta.LojaID, &a.Conta.Canal, &a.Topico, &a.Recurso, &a.Tentativas, &a.Corpo); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// processarAviso transforma o aviso em trabalho: um job de busca do recurso (juntado com outro igual ainda pendente: o aviso
// só diz «mudou», e vários avisos do mesmo pedido viram uma busca só). O aviso e o job nascem na mesma transação.
func (s *Service) processarAviso(ctx context.Context, tenant uuid.UUID, a avisoReservado) {
	defer jobs.Proteger(ctx, "canais: pânico no aviso", func(r any) {
		s.falharAviso(ctx, tenant, a, fmt.Errorf("pânico: %v", r))
	})
	err := s.db.Tx(sistema(ctx, tenant), func(tx pgx.Tx) error {
		switch a.Topico {
		case TopicoPedidos:
			if a.Recurso != "" {
				if err := s.enfileirar(ctx, tx, a.Conta.ID, JobPedido, a.Recurso, "pedido:"+a.Recurso, map[string]any{}, s.agora()); err != nil {
					return err
				}
			}
		case TopicoAnuncios:
			if a.Recurso != "" {
				if err := s.enfileirar(ctx, tx, a.Conta.ID, JobAnuncio, a.Recurso, "anuncio:"+a.Recurso, map[string]any{}, s.agora()); err != nil {
					return err
				}
			}
		case TopicoPerguntas:
			if a.Recurso != "" {
				if err := s.enfileirar(ctx, tx, a.Conta.ID, JobPergunta, a.Recurso, "pergunta:"+a.Recurso, map[string]any{}, s.agora()); err != nil {
					return err
				}
			}
		case TopicoMensagens:
			if a.Recurso != "" {
				if err := s.enfileirar(ctx, tx, a.Conta.ID, JobMensagem, a.Recurso, "mensagem:"+a.Recurso, map[string]any{}, s.agora()); err != nil {
					return err
				}
			}
		case TopicoDesinstalado, TopicoClienteRedact, TopicoClienteDados, TopicoLojaRedact:
			if err := s.tratarPrivacidade(ctx, tx, tenant, a); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE mkt_avisos SET estado = 'feito', processado_em = now(), reservado_ate = NULL, erro = '', corpo = '' WHERE id = $1`, a.ID)
		return err
	})
	if err != nil {
		s.falharAviso(ctx, tenant, a, err)
	}
}

// falharAviso devolve o aviso à fila com espera crescente; depois de MaxTentativas fica «falhou» (e vai à atividade).
func (s *Service) falharAviso(ctx context.Context, tenant uuid.UUID, a avisoReservado, erro error) {
	gravar, cancel := context.WithTimeout(context.WithoutCancel(sistema(ctx, tenant)), 15*time.Second)
	defer cancel()
	estado, quando := "pendente", s.agora().Add(s.cfg.Espera(a.Tentativas))
	if a.Tentativas >= s.cfg.MaxTentativas {
		estado = "falhou"
	}
	err := s.db.Tx(gravar, func(tx pgx.Tx) error {
		_, e := tx.Exec(gravar, `UPDATE mkt_avisos SET estado = $2, proxima_em = $3, reservado_ate = NULL, erro = $4,
			processado_em = CASE WHEN $2 = 'falhou' THEN now() END,
			corpo = CASE WHEN $2 = 'falhou' THEN ''::bytea ELSE corpo END WHERE id = $1`, a.ID, estado, quando, texto.Limitar(erro.Error(), 500))
		if e != nil || estado != "falhou" {
			return e
		}
		return s.registrar(gravar, tx, a.Conta.ID, "falha_aviso", "erro", "Não foi possível tratar um aviso do canal.", map[string]any{"aviso": a.ID, "topico": a.Topico})
	})
	if err != nil {
		slog.ErrorContext(ctx, "canais: gravar a falha do aviso", "aviso", a.ID, "err", err)
	}
}
