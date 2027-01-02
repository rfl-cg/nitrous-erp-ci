package mensageria

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/whatsapp/graph"
)

const (
	reservaEnvio  = 2 * time.Minute // se o processo cair no meio, outra rodada retoma depois disto
	limiteEnvio   = 30 * time.Second
	intervaloRoda = 5 * time.Second
)

// Lote é quantas mensagens uma rodada reserva (os testes baixam para provar rodadas concorrentes).
var Lote = 20

// EsperaLimite é o tempo que uma mensagem espera quando o canal já usou o limite por minuto.
var EsperaLimite = 15 * time.Second

// Iniciar roda o envio em segundo plano até ctx terminar. Devolve um canal que fecha quando a rotina parou.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	jobs.Go(ctx, "mensageria: envio", func() {
		defer wg.Done()
		rotina := jobs.Rotina{Rotulo: "mensageria: envio", Intervalo: intervaloRoda}
		jobs.Anunciar(ctx, rotina)
		for ctx.Err() == nil {
			var n int
			err := jobs.Acompanhada(ctx, rotina, func(ctx context.Context) (e error) {
				if n, e = s.Rodada(ctx); e != nil && ctx.Err() == nil {
					observ.Falha(ctx, "mensageria.rodada", e)
				}
				return e
			})
			if n > 0 && err == nil {
				continue
			}
			_ = espera.Dormir(ctx, intervaloRoda) // cancelado: o laço confere o contexto e sai
		}
	})
	s.iniciarLimpeza(ctx, &wg)
	wg.Add(1)
	jobs.Go(ctx, "mensageria: arquivos por baixar", func() {
		defer wg.Done()
		s.iniciarRetomada(ctx)
	})
	jobs.Go(ctx, "mensageria: fechamento", func() { wg.Wait(); close(pronto) })
	return pronto
}

type reserva struct {
	id, tenant, token uuid.UUID
	// sigiloso é o texto que só existe na memória (EnviarSigiloso): vai ao provedor no lugar do que a fila guarda. Uma tentativa só.
	sigiloso string
	canal    string // tipo do canal (CD-36: só o WhatsApp consulta a pausa)
}

// Rodada reserva um lote de mensagens vencidas (entre empresas, como nitrous_sys) e envia cada uma dentro da própria
// empresa. Cada reserva leva um token: só quem o tem grava o resultado. Devolve quantas tratou.
func (s *Service) Rodada(ctx context.Context) (int, error) {
	var lote []reserva
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			WITH escolhidas AS (
				SELECT id FROM msg_outbox
				WHERE ((estado = 'pendente' AND proxima_em <= now()) OR (estado = 'em_andamento' AND reservado_ate < now()))
					-- CD-36: em pausa, o WhatsApp das empresas nem é reservado (sem gastar tentativa); o que já venceu o prazo segue para ser encerrado
					AND NOT (canal_tipo = 'whatsapp' AND (expira_em IS NULL OR expira_em > $3) AND `+sqlPausado+`)
				ORDER BY proxima_em LIMIT $1 FOR UPDATE SKIP LOCKED
			)
			UPDATE msg_outbox o SET estado = 'em_andamento', tentativas = o.tentativas + 1, reservado_ate = now() + $2::interval,
				reserva_token = gen_random_uuid(), atualizado_em = now()
			FROM escolhidas e WHERE o.id = e.id RETURNING o.id, o.tenant_id, o.reserva_token, o.canal_tipo`, Lote, fmt.Sprintf("%d milliseconds", reservaEnvio.Milliseconds()), s.agora())
		if err != nil {
			return err
		}
		lote, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (reserva, error) {
			var x reserva
			return x, r.Scan(&x.id, &x.tenant, &x.token, &x.canal)
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	for _, r := range lote {
		s.enviar(ctx, r)
	}
	return len(lote), nil
}

type paraEnviar struct {
	canal      *canalInterno
	m          Mensagem
	finalidade string
	tentativas int
	max        int
}

func (r reserva) contexto(ctx context.Context) context.Context {
	return authctx.With(ctx, authctx.Principal{TenantID: r.tenant, Tipo: "sistema", Nome: "Mensageria", Canal: "sistema"})
}

// enviar trata uma mensagem reservada. Primeiro confere a reserva (token), o canal, o consentimento e o limite, e
// ocupa um lugar no limite e grava a marca «enviando» na mesma transação (sob trava do canal). Só depois chama o
// provedor, fora de qualquer transação, e por fim grava o resultado se a reserva ainda for dele.
func (s *Service) enviar(ctx context.Context, r reserva) {
	ctx = r.contexto(ctx)
	var pe paraEnviar
	var conta Conta
	var decisao string // vazio: pode enviar; senão, motivo do bloqueio
	var adiar, perdida, retida bool
	var expira *time.Time // aviso com hora marcada: não se adia além disto
	espera := EsperaLimite
	// CD-36: a pausa pode ter sido ligada depois da reserva, ou o envio é imediato. Lida antes da transação da empresa.
	var pausado bool
	var err error
	if r.canal == CanalWhatsApp {
		pausado, err = s.whatsappPausado(ctx)
	}
	if err != nil { // o provedor nem foi chamado: volta para a fila sem contar tentativa (o segredo não espera)
		observ.Falha(ctx, "mensageria.pausa", err)
		if r.sigiloso != "" {
			s.concluir(ctx, r, `estado = 'bloqueada', erro = $3`, MotivoLimite)
			return
		}
		s.concluir(ctx, r, `estado = 'pendente', tentativas = greatest(tentativas - 1, 0), proxima_em = now() + $3::interval`, fmt.Sprintf("%d milliseconds", EsperaLimite.Milliseconds()))
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var destino, canalTipo, origem string
		var marca *time.Time
		var botoes, modeloVars []byte
		var modeloNome, modeloIdioma string
		if err := tx.QueryRow(ctx, `SELECT tipo_mensagem, destino, texto, arquivo_ref, arquivo_nome, arquivo_tipo, chave_idempotencia, finalidade, tentativas, max_tentativas, canal_tipo, enviando_desde, botoes,
			modelo_nome, modelo_idioma, modelo_vars, expira_em, origem
			FROM msg_outbox WHERE id = $1 AND estado = 'em_andamento' AND reserva_token = $2 FOR UPDATE`, r.id, r.token).
			Scan(&pe.m.Tipo, &destino, &pe.m.Texto, &pe.m.ArquivoRef, &pe.m.ArquivoNome, &pe.m.ArquivoTipo, &pe.m.Chave, &pe.finalidade, &pe.tentativas, &pe.max, &canalTipo, &marca, &botoes,
				&modeloNome, &modeloIdioma, &modeloVars, &expira, &origem); err != nil {
			if err == pgx.ErrNoRows {
				perdida = true // outra rodada já tratou ou a reserva venceu e passou a outro
				return nil
			}
			return err
		}
		pe.m.Destino = destino
		if r.sigiloso != "" {
			pe.m.Texto = r.sigiloso
		}
		if err := db.DecodificarJSON(botoes, &pe.m.Botoes, "msg_outbox.botoes"); err != nil {
			return err
		}
		if modeloNome != "" {
			pe.m.Modelo = &ModeloEnvio{Nome: modeloNome, Idioma: modeloIdioma}
			if err := db.DecodificarJSON(modeloVars, &pe.m.Modelo.Variaveis, "msg_outbox.modelo_vars"); err != nil {
				return err
			}
		}
		pe.m.PossivelDuplicata = marca != nil
		if marca != nil {
			// a tentativa anterior morreu depois de marcar «enviando»: pode ter saído, e o console nunca reprocessa esta mensagem
			if _, err := tx.Exec(ctx, `UPDATE msg_outbox SET pode_ter_enviado = true WHERE id = $1`, r.id); err != nil {
				return err
			}
		}
		// depois da marca acima: reter não pode apagar o «pode ter saído» da tentativa que caiu
		if pausado && (expira == nil || s.agora().Before(*expira)) {
			retida = true
			return nil
		}
		c, err := canalDoTipo(ctx, tx, canalTipo)
		if err != nil {
			return err
		}
		pe.canal = c
		if c == nil || !c.ativo {
			decisao = MotivoCanalInativo
			return nil
		}
		if decisao, err = s.conferirNaHora(ctx, tx, origem, pe.m.Chave, destino); err != nil || decisao != "" {
			return err
		}
		// Aviso com hora marcada: decide de novo agora, e encerra em vez de esperar.
		if expira != nil {
			if !s.agora().Before(*expira) {
				decisao = MotivoPrazo
				return nil
			}
			rev, err := consentimentoRevogado(ctx, tx, canalTipo, destino)
			if err != nil {
				return err
			}
			if rev {
				decisao = MotivoRevogado
				return nil
			}
			if em, fim := c.reg.emSilencio(s.agora()); em {
				// a origem que pediu (EsperarFimDoSilencio) espera o fim, como a mensagem a cliente; as demais são encerradas
				if !s.esperaFimDoSilencio(origem) || r.sigiloso != "" || !fim.Before(*expira) {
					decisao = MotivoSilencio
					return nil
				}
				adiar, espera = true, ateOFim(fim, s.agora())
				return nil
			}
		}
		switch {
		case pe.finalidade == FinalidadeCliente:
			ok, err := ConsentimentoVigente(ctx, tx, canalTipo, destino)
			if err != nil {
				return err
			}
			if !ok {
				decisao = MotivoSemConsent
				return nil
			}
		case pe.finalidade == FinalidadeResposta:
			// Resposta a quem escreveu primeiro: sem opt-in, mas nunca a quem pediu para sair, e só dentro da janela de 24 h.
			// O modelo aprovado do WhatsApp oficial não é retido (WA-CLOUD-03): a Meta o aceita fora da janela.
			rev, err := consentimentoRevogado(ctx, tx, canalTipo, destino)
			if err != nil {
				return err
			}
			if rev {
				decisao = MotivoRevogado
				return nil
			}
			if c.provedor == ProvedorMetaCloud && pe.m.Modelo != nil {
				break
			}
			janela, err := janelaAberta(ctx, tx, c.id, destino)
			if err != nil {
				return err
			}
			if !janela {
				decisao = MotivoSemJanela
				return nil
			}
		}
		// WhatsApp oficial: a janela pode ter fechado entre o pedido e o envio; fora dela só modelo aprovado sai (a Meta recusaria o resto).
		if c.provedor == ProvedorMetaCloud && pe.m.Modelo == nil && pe.finalidade != FinalidadeResposta {
			janela, err := janelaAberta(ctx, tx, c.id, destino)
			if err != nil {
				return err
			}
			if !janela {
				decisao = MotivoForaJanelaOficial
				return nil
			}
		}
		// Horário de silêncio (só para o que parte de nós, a cliente): a mensagem espera o fim do silêncio, sem gastar tentativa.
		if pe.finalidade == FinalidadeCliente {
			if em, fim := c.reg.emSilencio(s.agora()); em {
				adiar, espera = true, ateOFim(fim, s.agora())
				return nil
			}
		}
		// Limite por minuto do canal: a trava do canal faz a conferência e a ocupação do lugar serem uma coisa só, mesmo
		// com várias rodadas ao mesmo tempo. Passou do limite, a mensagem espera sem gastar tentativa.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "msgcanal:"+c.id.String()); err != nil {
			return err
		}
		var usados int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM msg_outbox WHERE canal_id = $1 AND id <> $2 AND slot_em > now() - interval '1 minute'`, c.id, r.id).Scan(&usados); err != nil {
			return err
		}
		if usados >= c.limite {
			adiar = true
			return nil
		}
		// Tetos por dia (canal) e por contato (a clientes): passou, espera uma hora sem gastar tentativa.
		var noDia, doContato int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE true), count(*) FILTER (WHERE destino = $3 AND finalidade = 'cliente')
			FROM msg_outbox WHERE canal_id = $1 AND id <> $2 AND slot_em > now() - interval '24 hours'`, c.id, r.id, destino).Scan(&noDia, &doContato); err != nil {
			return err
		}
		if noDia >= c.reg.dia || (pe.finalidade == FinalidadeCliente && doContato >= c.reg.contato) {
			adiar, espera = true, time.Hour
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE msg_outbox SET slot_em = now(), enviando_desde = now() WHERE id = $1`, r.id); err != nil {
			return err
		}
		conta, err = s.abrirConta(c, r.tenant)
		return err
	})
	gravar, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	switch {
	case perdida:
		return
	case err == nil && retida && r.sigiloso != "": // o segredo não espera o fim da pausa
		s.concluir(gravar, r, `estado = 'bloqueada', tentativas = greatest(tentativas - 1, 0), erro = $3`, motivoPausa)
		return
	case err == nil && retida: // fica como estava, sem tentativa contada
		s.concluir(gravar, r, `estado = 'pendente', tentativas = greatest(tentativas - 1, 0), proxima_em = now() + $3::interval`, "0 milliseconds")
		return
	case err != nil:
		s.falhar(gravar, r, pe.tentativas, pe.max, err, pe.m.PossivelDuplicata) // a transação desfez a marca: nada foi ao provedor agora; só conta o que já vinha de antes
		return
	case decisao != "":
		s.concluir(gravar, r, `estado = 'bloqueada', erro = $3`, decisao)
		return
	case adiar && expira != nil && !s.agora().Add(espera).Before(*expira): // o limite empurraria para depois do prazo
		s.concluir(gravar, r, `estado = 'bloqueada', tentativas = greatest(tentativas - 1, 0), erro = $3`, MotivoPrazo)
		return
	case adiar && r.sigiloso != "": // o segredo não fica guardado para depois: encerra, e quem pediu usa outro canal
		s.concluir(gravar, r, `estado = 'bloqueada', tentativas = greatest(tentativas - 1, 0), erro = $3`, MotivoLimite)
		return
	case adiar:
		s.concluir(gravar, r, `estado = 'pendente', tentativas = greatest(tentativas - 1, 0), proxima_em = now() + $3::interval`, fmt.Sprintf("%d milliseconds", espera.Milliseconds()))
		return
	}
	p := s.provedor(pe.canal.provedor)
	if p == nil || !p.Disponivel() {
		s.falhar(gravar, r, pe.tentativas, pe.max, Permanente(Falha("provedor_indisponivel", "o provedor do canal não está disponível", fmt.Errorf("provedor %q indisponível", pe.canal.provedor))), pe.m.PossivelDuplicata) // o provedor nem foi chamado
		return
	}
	if conta, err = s.completarConta(ctx, pe.canal, conta); err != nil {
		s.falhar(gravar, r, pe.tentativas, pe.max, err, false) // o provedor nem foi chamado
		return
	}
	envioCtx, cancelEnvio := context.WithTimeout(ctx, limiteEnvio)
	defer cancelEnvio()
	res, err := p.Enviar(envioCtx, conta, pe.m)
	if err != nil {
		s.falhar(gravar, r, pe.tentativas, pe.max, err, true) // erro depois da chamada: pode ter saído (timeout, conexão caída)
		return
	}
	if !s.concluir(gravar, r, `estado = 'enviada', id_externo = $3, enviado_em = now(), erro = ''`, res.IDExterno) {
		// A reserva venceu durante o envio e outra rodada assumiu: a mensagem pode sair duas vezes se o adaptador não
		// deduplicar por Mensagem.Chave. Nada a gravar aqui (o resultado é da nova reserva).
		slog.WarnContext(ctx, "mensageria: reserva perdida depois de enviar; o adaptador precisa deduplicar por Chave", "mensagem", r.id)
	}
}

// ateOFim é quanto a mensagem espera pelo fim do horário de silêncio (pelo menos um minuto).
func ateOFim(fim, agora time.Time) time.Duration { return max(fim.Sub(agora), time.Minute) }

// concluir grava o resultado só se a reserva ainda for desta rodada (token e estado). Devolve false quando não era.
// `atribuicoes` usa $3 como argumento; a marca «enviando», a reserva e o token são limpos.
func (s *Service) concluir(ctx context.Context, r reserva, atribuicoes string, arg any) bool {
	ctx = r.contexto(ctx)
	var ok bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// x:ok sql: atribuicoes são os quatro literais de concluir (valor em $3) e strconv.FormatBool
		n, err := tx.Exec(ctx, `UPDATE msg_outbox SET `+atribuicoes+`, reservado_ate = NULL, reserva_token = NULL, enviando_desde = NULL, atualizado_em = now()
			WHERE id = $1 AND reserva_token = $2 AND estado = 'em_andamento'`, r.id, r.token, arg)
		ok = err == nil && n.RowsAffected() == 1
		return err
	}); err != nil {
		observ.Falha(ctx, "mensageria.gravar", err)
		slog.ErrorContext(ctx, "mensageria: gravar resultado", "mensagem", r.id, "err", Mascarar(err.Error()))
		return false
	}
	return ok
}

// falhar decide entre nova tentativa (espera crescente) e caixa dos mortos. Na coluna erro vai só código e frase
// segura (ErroSeguro); o detalhe completo vai para o log com números e tokens mascarados.
func (s *Service) falhar(ctx context.Context, r reserva, tentativa, max int, cause error, podeTerEnviado bool) {
	var perm ErroPermanente
	definitivo := errors.As(cause, &perm)
	morta := definitivo || tentativa >= max
	seguro := ErroSeguro(cause)
	detalhe := Mascarar(cause.Error())
	if r.sigiloso != "" { // a resposta do provedor pode repetir o texto: do sigiloso só vai ao log o código seguro
		detalhe = seguro
	}
	slog.WarnContext(ctx, "mensageria: falha no envio", "mensagem", r.id, "tentativa", tentativa, "definitivo", definitivo, "erro", detalhe)
	if morta {
		if s.concluir(ctx, r, `estado = 'morta', erro = $3, pode_ter_enviado = pode_ter_enviado OR `+strconv.FormatBool(podeTerEnviado), seguro) {
			ctx = r.contexto(ctx)
			_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
				return audit.Log(ctx, tx, "mensagem", r.id, "morta", map[string]any{"tentativas": tentativa, "definitivo": definitivo, "erro": seguro})
			})
		}
		return
	}
	s.concluirEspera(ctx, r, seguro, Espera(tentativa), podeTerEnviado)
}

func (s *Service) concluirEspera(ctx context.Context, r reserva, erro string, espera time.Duration, podeTerEnviado bool) {
	ctx = r.contexto(ctx)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE msg_outbox SET estado = 'pendente', erro = $3, pode_ter_enviado = pode_ter_enviado OR $5, proxima_em = now() + $4::interval, reservado_ate = NULL, reserva_token = NULL, enviando_desde = NULL, atualizado_em = now()
			WHERE id = $1 AND reserva_token = $2 AND estado = 'em_andamento'`, r.id, r.token, erro, fmt.Sprintf("%d milliseconds", espera.Milliseconds()), podeTerEnviado)
		return err
	}); err != nil {
		observ.Falha(ctx, "mensageria.falhar", err)
		slog.ErrorContext(ctx, "mensageria: gravar falha", "mensagem", r.id, "err", Mascarar(err.Error()))
	}
}

// completarConta acrescenta à conta as credenciais que o provedor guarda fora do canal: o WhatsApp oficial as tem na Central de integrações
// (cifradas lá). Fora da transação do envio, porque a Central abre a própria. Sem conexão, a mensagem vai para a caixa dos mortos com o
// motivo (não adianta repetir até a empresa conectar a conta; depois ela devolve à fila).
func (s *Service) completarConta(ctx context.Context, c *canalInterno, conta Conta) (Conta, error) {
	if c.provedor != ProvedorMetaCloud {
		return conta, nil
	}
	cred, err := s.credenciaisDoCanal(ctx, c.remetente)
	if err != nil {
		if errors.Is(err, ErroSemConexao) {
			return conta, Permanente(Falha("sem_conexao", "a conta do WhatsApp oficial não está conectada na Central de integrações", err))
		}
		return conta, Falha("credenciais_indisponiveis", "não foi possível abrir as credenciais do WhatsApp oficial", err)
	}
	conta.Credenciais = cred
	return conta, nil
}

// credenciaisCentral abre as credenciais da conexão do WhatsApp oficial da empresa do ctx.
// numero vazio: a conexão mais antiga; com número (phone_number_id), só a conexão desse número (a empresa pode ter mais de uma).
func (s *Service) credenciaisCentral(ctx context.Context, numero string) (map[string]string, error) {
	if s.Credenciais == nil {
		return nil, ErroSemConexao
	}
	return s.Credenciais(ctx, graph.Provedor, numero)
}

// credenciaisDoCanal escolhe a conexão pelo remetente do canal quando ele é o phone_number_id de uma conexão da empresa (empresa com mais de
// um número escolhe de qual enviar; sem conexão desse número, ErroSemConexao); remetente que não é só dígitos (o número de exibição, com
// «+», espaços ou traços) cai na conexão mais antiga.
func (s *Service) credenciaisDoCanal(ctx context.Context, remetente string) (map[string]string, error) {
	if r := strings.TrimSpace(remetente); r != "" && br.SoDigitos(r) {
		// remetente numérico é um phone_number_id escolhido de propósito: sem conexão dele não se envia por outro número
		return s.credenciaisCentral(ctx, r)
	}
	return s.credenciaisCentral(ctx, "")
}
