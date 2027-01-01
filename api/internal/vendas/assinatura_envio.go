package vendas

// ASS-01: «Gerar e-Assinaturas» em lote. Não existe forma nova de assinar: o cliente aceita pelo link público de sempre
// (assinatura.go). Este arquivo só decide quais documentos recebem o link, manda pelo envio em lote existente (Enviar: modelo da
// empresa, histórico em «Envios», supressão de e-mail) e registra o reenvio na auditoria, no máximo uma vez por dia por documento.
// O lembrete automático (opcional, desligado por padrão) é publicado pela rotina diária (platform/eventos) e reenvia por aqui.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/perms"
)

// AcaoAssinaturaEnviada é o registro de auditoria de cada envio para assinatura (a rotina de lembrete também o lê).
const AcaoAssinaturaEnviada = "assinatura_enviada"

type AssinaturaIgnorado struct {
	ID      uuid.UUID `json:"id"`
	Numero  int64     `json:"numero"`
	Cliente string    `json:"cliente"`
	Motivo  string    `json:"motivo" doc:"Por que o documento não recebeu o link"`
}

type AssinaturaLoteResultado struct {
	Enviados  int                  `json:"enviados"`
	Falhas    []string             `json:"falhas"`
	Ignorados []AssinaturaIgnorado `json:"ignorados" doc:"Documentos que não exigem assinatura, já assinados ou já enviados hoje; nada foi enviado a eles"`
	SemEmail  bool                 `json:"sem_email" doc:"O servidor de e-mail não está configurado"`
	Texto     string               `json:"texto" doc:"Texto pronto (para WhatsApp)"`
	Link      string               `json:"link"`
}

// EnviarParaAssinatura manda o link de assinatura aos clientes dos documentos que exigem e ainda esperam o aceite
// (estado pendente ou alterado). Os demais voltam em Ignorados, com o motivo.
func (s *Service) EnviarParaAssinatura(ctx context.Context, etapa string, ids []uuid.UUID, in EnviarInput) (AssinaturaLoteResultado, error) {
	if err := perms.Require(ctx, perm(etapa, "editar")); err != nil {
		return AssinaturaLoteResultado{}, err
	}
	return s.enviarAssinaturas(ctx, etapa, ids, in, false)
}

func (s *Service) enviarAssinaturas(ctx context.Context, etapa string, ids []uuid.UUID, in EnviarInput, lembrete bool) (AssinaturaLoteResultado, error) {
	out := AssinaturaLoteResultado{Falhas: []string{}, Ignorados: []AssinaturaIgnorado{}}
	canal := in.CanalVenda
	if canal == "" {
		canal = "email"
	}
	visto := map[uuid.UUID]bool{}
	for _, id := range ids {
		if visto[id] {
			continue
		}
		visto[id] = true
		ignora := func(numero int64, cliente, motivo string) {
			out.Ignorados = append(out.Ignorados, AssinaturaIgnorado{ID: id, Numero: numero, Cliente: cliente, Motivo: motivo})
		}
		// confere o documento e reserva o envio do dia; quem perdeu a reserva (outro clique, outro lote) não manda de novo
		var p Pedido
		var motivo string
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			var err error
			if p, err = obterPedido(ctx, tx, id, false); err != nil {
				return err
			}
			if motivo, err = motivoSemAssinatura(p, etapa); err != nil || motivo != "" {
				return err
			}
			r, err := tx.Exec(ctx, `INSERT INTO assinatura_envios (tenant_id, pedido_id, dia, canal, lembrete, ator_nome)
				VALUES (app_tenant(), $1, $2::date, $3, $4, $5) ON CONFLICT DO NOTHING`, id, br.Hoje(), canal, lembrete, authctx.Atual(ctx).Nome)
			if err == nil && r.RowsAffected() == 0 {
				motivo = "O link já foi enviado hoje; o reenvio é permitido a partir de amanhã."
			}
			return err
		})
		if ae, ok := apperr.As(err); ok && (ae.Kind == apperr.KindNotFound || ae.Kind == apperr.KindForbidden) {
			if ae.Kind == apperr.KindNotFound {
				ignora(0, "", "Documento não encontrado.")
			} else {
				ignora(0, "", "Sem acesso à loja deste documento.")
			}
			continue
		}
		if err != nil {
			return out, err
		}
		if motivo != "" {
			ignora(p.Numero(), p.ClienteNome, motivo)
			continue
		}
		// um por vez: só o envio que deu certo mantém a reserva do dia
		r, err := s.Enviar(ctx, etapa, []uuid.UUID{id}, in)
		if err == nil {
			out.SemEmail = out.SemEmail || r.SemEmail
			out.Falhas = append(out.Falhas, r.Falhas...)
			out.Texto, out.Link = r.Texto, r.Link
		}
		if err != nil || r.Enviados == 0 || len(r.Falhas) > 0 {
			if e2 := s.liberarEnvioAssinatura(ctx, id); e2 != nil && err == nil {
				err = e2
			}
			if err != nil {
				return out, err
			}
			continue
		}
		out.Enviados += r.Enviados
		err = s.db.Tx(ctx, func(tx pgx.Tx) error {
			return audit.Log(ctx, tx, "pedido", id, AcaoAssinaturaEnviada, map[string]any{"canal": canal, "lembrete": lembrete})
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// liberarEnvioAssinatura desfaz a reserva do dia de um envio que não saiu.
func (s *Service) liberarEnvioAssinatura(ctx context.Context, id uuid.UUID) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM assinatura_envios WHERE pedido_id = $1 AND dia = $2::date`, id, br.Hoje())
		return err
	})
}

// motivoSemAssinatura devolve por que o documento não recebe o link (vazio = recebe).
func motivoSemAssinatura(p Pedido, etapa string) (string, error) {
	switch {
	case p.ConvertidoEm != nil && etapa == Orcamento:
		return "Orçamento já convertido em venda: envie a assinatura pela venda.", nil
	case p.ConvertidoEm != nil:
		return "Venda gerada de um orçamento: o aceite pelo link é válido apenas para orçamento.", nil
	case p.Etapa != etapa:
		return fmt.Sprintf("O documento não está na etapa «%s»: envie pela lista correspondente.", etapa), nil
	case situacaoCancela(p.Situacao):
		return "Documento cancelado não pode ser assinado.", nil
	case !p.Assinatura.Exigida:
		return fmt.Sprintf("A situação «%s» não exige assinatura.", p.Situacao.Nome), nil
	case p.Assinatura.Estado == AssinAssinado:
		return fmt.Sprintf("Já assinado por %s.", p.Assinatura.Nome), nil
	case p.Assinatura.Estado != AssinPendente && p.Assinatura.Estado != AssinAlterado:
		return "O documento não está aguardando assinatura.", nil
	}
	return "", nil
}

// ---------- Lembrete automático (opcional) ----------

type LembreteAssinatura struct {
	Ativo  bool `json:"ativo" doc:"Desativado por padrão"`
	Dias   int  `json:"dias" minimum:"1" maximum:"60" default:"3" doc:"Dias sem aceite, contados do último envio, para reenviar o link"`
	Maximo int  `json:"maximo" minimum:"1" maximum:"5" default:"2" doc:"Quantos lembretes por documento, no máximo"`
}

func (s *Service) LembreteAssinatura(ctx context.Context) (LembreteAssinatura, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.ver"); err != nil {
		return LembreteAssinatura{}, err
	}
	out := LembreteAssinatura{Dias: 3, Maximo: 2}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT ativo, dias, maximo FROM assinatura_lembretes`).Scan(&out.Ativo, &out.Dias, &out.Maximo)
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	})
	return out, err
}

func (s *Service) SalvarLembreteAssinatura(ctx context.Context, in LembreteAssinatura) (LembreteAssinatura, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar"); err != nil {
		return LembreteAssinatura{}, err
	}
	f := apperr.Fields{}
	if in.Dias < 1 || in.Dias > 60 {
		f.Add("dias", "Informe de 1 a 60 dias.")
	}
	if in.Maximo < 1 || in.Maximo > 5 {
		f.Add("maximo", "Informe de 1 a 5 lembretes.")
	}
	if err := f.Err(); err != nil {
		return LembreteAssinatura{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO assinatura_lembretes (tenant_id, ativo, dias, maximo) VALUES (app_tenant(), $1, $2, $3)
			ON CONFLICT (tenant_id) DO UPDATE SET ativo = $1, dias = $2, maximo = $3, atualizado_em = now()`, in.Ativo, in.Dias, in.Maximo)
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "assinatura_lembrete", uuid.Nil, "salvo", in)
	})
	return in, err
}

// NomeConsumidorAssinaturas identifica o consumidor do lembrete no despachante de eventos.
const NomeConsumidorAssinaturas = "assinaturas"

type consumidorAssinaturas struct{ s *Service }

// ConsumidorAssinaturas recebe «assinatura.lembrete» (publicado pela rotina diária) e reenvia o link pelo mesmo caminho do lote.
func (s *Service) ConsumidorAssinaturas() eventos.Consumidor { return consumidorAssinaturas{s} }

func (consumidorAssinaturas) Nome() string { return NomeConsumidorAssinaturas }

func (c consumidorAssinaturas) Tratar(ctx context.Context, e eventos.EventoSistema) error {
	if e.Tipo != eventos.AssinaturaLembrete {
		return nil
	}
	var carga struct {
		Etapa string `json:"etapa"`
	}
	if err := json.Unmarshal(e.Carga, &carga); err != nil || (carga.Etapa != Orcamento && carga.Etapa != Venda) {
		return nil // carga que não é nossa: não adianta tentar de novo
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: e.TenantID, Nome: "Lembrete de assinatura", Tipo: "sistema", Canal: "agendador", TodasLojas: true,
		Perms: []string{perm(Orcamento, "ver"), perm(Venda, "ver"), perm(Orcamento, "editar"), perm(Venda, "editar")}})
	r, err := c.s.enviarAssinaturas(ctx, carga.Etapa, []uuid.UUID{e.AgregadoID}, EnviarInput{}, true)
	if err != nil {
		return err
	}
	// causa permanente (sem servidor de e-mail, cliente sem e-mail, endereço suprimido, já enviado hoje, documento que não pede mais
	// assinatura): registra e não tenta de novo. Só a falha que pode passar (SMTP fora do ar) devolve erro para o despachante repetir.
	if r.SemEmail {
		slog.WarnContext(ctx, "lembrete de assinatura: sem servidor de e-mail configurado", "pedido", e.AgregadoID)
		return nil
	}
	for _, i := range r.Ignorados {
		slog.InfoContext(ctx, "lembrete de assinatura ignorado", "pedido", i.ID, "motivo", i.Motivo)
	}
	var transitorias []string
	for _, f := range r.Falhas {
		if strings.Contains(f, "não tem e-mail") || strings.Contains(f, mail.ErrEnderecoSuprimido.Error()) {
			slog.InfoContext(ctx, "lembrete de assinatura não enviado", "pedido", e.AgregadoID, "motivo", f)
			continue
		}
		transitorias = append(transitorias, f)
	}
	if len(transitorias) > 0 {
		return fmt.Errorf("lembrete de assinatura: %s", strings.Join(transitorias, "; "))
	}
	return nil
}
