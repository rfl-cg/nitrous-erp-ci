package migracao

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// A prévia lê o GestãoClick inteiro e pode levar minutos (limite de requisições deles): roda em segundo plano, pela mesma fila e
// pelo mesmo andamento da execução (uma linha de tipo «previa» em migracao_gc_execucoes). Quem pede espera um pouco; se não
// terminar, recebe «lendo» e consulta de novo. A prévia guardada some quando outra é pedida ou a migração começa.

// EsperaDaPrevia é quanto o pedido segura a resposta: bem abaixo do limite do proxy. Variável só para o teste encurtar.
var EsperaDaPrevia = 8 * time.Second

// validadeDaPrevia: passada ela, o que foi lido do GestãoClick é velho demais para decidir.
const validadeDaPrevia = 24 * time.Hour

var errPreviaTrocada = errors.New("a prévia foi trocada por outra ou a migração começou")

// PreviaGC começa a prévia e devolve o resultado, ou o andamento (status «lendo») quando ela passa de EsperaDaPrevia.
func (s *Service) PreviaGC(ctx context.Context, in ExecucaoGCInput) (PreviaGC, error) {
	// a escolha guardada é a que a pessoa fez: sem data, o corte continua «90 dias antes do dia», não a data de hoje
	corte := strings.TrimSpace(in.Opcoes.ContasDesde)
	if err := s.validarExecucao(ctx, &in); err != nil {
		return PreviaGC{}, err
	}
	// sem tokens guardados a resposta é na hora, sem criar linha
	if _, err := s.cliente(ctx, 0); err != nil {
		return PreviaGC{}, err
	}
	id := uuid.Must(uuid.NewV7())
	pr := authctx.Atual(ctx)
	mapa, _ := json.Marshal(in.MapaLojas)
	escolha := in.Opcoes
	escolha.ContasDesde = corte
	opc, _ := json.Marshal(escolha)
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// com uma importação sendo desfeita, a prévia leria um estado pela metade
		var desfazendo bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migracao_gc_execucoes WHERE tipo = 'desfazer' AND status IN ('pendente','executando'))`).Scan(&desfazendo); err != nil {
			return err
		}
		if desfazendo {
			return apperr.Conflict("Há uma importação sendo desfeita nesta empresa. Aguarde a conclusão para gerar a prévia.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM migracao_gc_execucoes WHERE tipo = 'previa'`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO migracao_gc_execucoes (id, tenant_id, tipo, status, recursos, mapa_lojas, opcoes, criado_por, criado_por_nome)
			VALUES ($1, app_tenant(), 'previa', 'executando', $2, $3, $4, $5, $6)`, id, in.Recursos, mapa, opc, num.UUIDOuNil(pr.AtorID()), pr.Nome)
		if err != nil {
			return db.UnicaEmConflito(err, "Outra prévia acabou de começar. Tente novamente em instantes.")
		}
		return audit.Log(ctx, tx, "migracao_gestaoclick", id, "previa_iniciada", map[string]any{"recursos": in.Recursos})
	}); err != nil {
		return PreviaGC{}, err
	}
	bg := eventos.SemEventos(context.WithoutCancel(ctx))
	terminou := make(chan error, 1)
	fim, _ := s.gc.rodando.Iniciar(id)
	jobs.Go(ctx, "migração GC: prévia", func() {
		var err error
		defer func() {
			fim()
			terminou <- err
		}()
		defer jobs.Proteger(bg, "migração GC: a prévia parou por pânico", func(any) {
			err = apperr.Conflict("A prévia parou por um erro inesperado. Gere a prévia novamente.")
			s.falharPrevia(bg, id, err)
		}, "execucao", id)
		err = s.rodarPrevia(bg, id, in)
	})
	select {
	case err := <-terminou:
		if err != nil && !errors.Is(err, errPreviaTrocada) {
			return PreviaGC{}, err
		}
	case <-time.After(EsperaDaPrevia):
	case <-ctx.Done():
		return PreviaGC{}, ctx.Err()
	}
	return s.ObterPreviaGC(ctx, id)
}

// rodarPrevia calcula a prévia e guarda o andamento e o resultado na linha dela.
func (s *Service) rodarPrevia(ctx context.Context, id uuid.UUID, in ExecucaoGCInput) error {
	prog := map[string]*ProgressoGC{}
	for _, d := range recursosEmOrdem(in.Recursos) {
		prog[d.Chave] = &ProgressoGC{Recurso: d.Chave, Titulo: d.Titulo, Status: "pendente"}
	}
	gravar := func(sql string, args ...any) error {
		pb, _ := json.Marshal(prog)
		return s.db.Tx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE migracao_gc_execucoes SET progresso = $2, atualizado_em = now()`+sql+` WHERE id = $1 AND status = 'executando'`,
				append([]any{id, pb}, args...)...)
			if err == nil && tag.RowsAffected() == 0 {
				return errPreviaTrocada
			}
			return err
		})
	}
	// o que vai ser lido aparece desde o começo, antes da primeira página chegar
	if err := gravar(""); err != nil {
		return err
	}
	out, err := s.calcularPrevia(ctx, in, func(recurso string, lidos, total int, fim bool) error {
		p := prog[recurso]
		p.Lidos, p.Total, p.Status = lidos, max(lidos, total), "executando"
		if fim {
			p.Status = "concluido"
		}
		return gravar("")
	})
	if err == nil {
		b, merr := json.Marshal(out)
		if merr != nil {
			return merr
		}
		err = gravar(`, status = 'concluida', resultado = $3, concluido_em = now()`, b)
	}
	if err != nil && !errors.Is(err, errPreviaTrocada) {
		s.falharPrevia(ctx, id, err)
	}
	return err
}

func (s *Service) falharPrevia(ctx context.Context, id uuid.UUID, causa error) {
	msg := "Não foi possível ler o GestãoClick para a prévia. Tente novamente."
	if ae, ok := apperr.As(causa); ok {
		msg = ae.Msg
	} else {
		slog.ErrorContext(ctx, "migração GC: a prévia falhou", "execucao", id, "err", causa)
	}
	s.interromper(ctx, id, msg)
}

// ObterPreviaGC devolve a prévia guardada (id zero = a última): andamento enquanto lê, resultado quando termina, status «nenhuma»
// quando não há.
func (s *Service) ObterPreviaGC(ctx context.Context, id uuid.UUID) (PreviaGC, error) {
	out := PreviaGC{Status: "nenhuma"}
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return out, err
	}
	var x ExecucaoGC
	var resultado []byte
	var lidaEm *time.Time
	achou, vencida := false, false
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.recuperarExecucoes(ctx, tx); err != nil {
			return err
		}
		var err error
		var alvo *uuid.UUID
		if id != uuid.Nil {
			alvo = &id
		}
		x, _, err = lerExecucao(tx.QueryRow(ctx, `SELECT `+colsExecucao+` FROM migracao_gc_execucoes WHERE tipo = 'previa' AND ($1::uuid IS NULL OR id = $1) ORDER BY created_at DESC LIMIT 1`, alvo))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // sem prévia guardada: status «nenhuma»
		}
		if err != nil {
			return err
		}
		achou = true
		return tx.QueryRow(ctx, `SELECT resultado, concluido_em, coalesce(concluido_em < now() - $2::interval, false) FROM migracao_gc_execucoes WHERE id = $1`,
			x.ID, fmt.Sprintf("%d seconds", int(validadeDaPrevia.Seconds()))).Scan(&resultado, &lidaEm, &vencida)
	})
	if err != nil {
		return out, err
	}
	if achou {
		// o resultado traz dados dos recursos lidos: quem consulta precisa poder migrá-los
		for _, d := range recursosEmOrdem(x.Recursos) {
			for _, p := range d.perms {
				if err := perms.Require(ctx, p); err != nil {
					return out, err
				}
			}
		}
		if x.Status == "concluida" && !vencida {
			if err := db.DecodificarJSON(resultado, &out, "migracao_gc_execucoes.resultado"); err != nil {
				return out, err
			}
		}
		out.ID, out.Progresso, out.Mensagem = &x.ID, x.Progresso, x.Mensagem
		out.Escolha = &ExecucaoGCInput{Recursos: x.Recursos, MapaLojas: x.MapaLojas, Opcoes: x.Opcoes}
		switch x.Status {
		case "concluida":
			out.Status, out.LidaEm = "pronta", lidaEm
			if vencida {
				out.Status = "vencida"
			} else if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
				// conferidos na leitura, não guardados: corrigido o cadastro, a migração é liberada sem reler o GestãoClick
				var err error
				out.Impedimentos, err = s.impedimentos(ctx, tx, x.Recursos, x.MapaLojas, x.Opcoes)
				return err
			}); err != nil {
				return out, err
			}
		case "pendente", "executando":
			out.Status = "lendo"
		default:
			out.Status = "falhou"
		}
	}
	out.semNulos()
	return out, nil
}

// semNulos: listas vazias saem como [] também antes de o resultado existir.
func (p *PreviaGC) semNulos() {
	if p.Recursos == nil {
		p.Recursos = []PreviaRecursoGC{}
	}
	if p.Problemas == nil {
		p.Problemas = []ProblemaGC{}
	}
	if p.LojasSemMapa == nil {
		p.LojasSemMapa = []LojaGC{}
	}
	if p.Avisos == nil {
		p.Avisos = []string{}
	}
	if p.Progresso == nil {
		p.Progresso = []ProgressoGC{}
	}
	if p.Impedimentos == nil {
		p.Impedimentos = []ImpedimentoGC{}
	}
	if p.EstoqueIgnorado == nil {
		p.EstoqueIgnorado = []SaldoIgnoradoGC{}
	}
}
