package plataforma

// ---------- Tarefas agendadas sem execução (ALE-71A) ----------
// Toda rotina periódica do servidor avisa quando é programada e quando roda (jobs.Acompanhamento). A que passar do prazo, inclusive
// a que nunca executou, aparece em «Filas e tarefas» e vira alerta. Só são cobradas as rotinas que este servidor programou: a que
// saiu do código deixa uma linha na tabela e ninguém a cobra.

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
)

const (
	folgaMinimaTarefa  = 10 * time.Minute // piso do prazo das rotinas curtas
	folgaColeta        = 5 * time.Minute  // a coleta da VPS é cobrada mais cedo
	gravacaoDeTarefaEm = time.Minute      // uma rotina de poucos segundos grava no máximo uma vez por minuto
	rotuloDaColeta     = "console: coleta"
)

// nomesDasRetencoes completa «Retenção de dados: …» pelo nome de cada rotina de retenção.
var nomesDasRetencoes = map[string]string{
	"acesso-divergencias":     "divergências do modo sombra de acesso",
	"acesso-log":              "trilha de acesso",
	"aprovacao-propostas":     "alterações recusadas pela alçada",
	"assinaturas-foto":        "fotos das assinaturas de pedidos",
	"audit-log":               "histórico de alterações",
	"avisos":                  "avisos enviados por e-mail",
	"cadastros-repetidos":     "chaves de reenvio de cadastro",
	"canais":                  "registros dos canais de venda",
	"cliente-portal-links":    "links do portal do cliente",
	"conversas-arquivos":      "arquivos recebidos nas conversas",
	"email-codigos":           "códigos de confirmação de e-mail",
	"entrada-xml":             "e-mails de XML de entrada",
	"eventos":                 "eventos do sistema",
	"geocodificacoes":         "cache de endereços no mapa",
	"idempotencia":            "chaves de reenvio de operações",
	"importacoes-abandonadas": "importações abandonadas",
	"integracoes-eventos":     "histórico das integrações",
	"liberacao-observacoes":   "uso de serviços fora do plano",
	"marketing-eventos":       "eventos de marketing",
	"notificacoes":            "notificações",
	"oauth-clientes":          "aplicativos conectados sem uso",
	"oauth-codigos":           "códigos de autorização de aplicativos",
	"oauth-tokens":            "acessos vencidos de aplicativos",
	"refresh-tokens":          "sessões vencidas",
	"rotas-visitas":           "localização e fotos de visitas",
	"seguranca":               "alertas e dispositivos de segurança",
	"senha-redefinicoes":      "links de redefinição de senha",
	"telegram-codigos":        "códigos de vínculo do Telegram",
	"webhook-entregas":        "entregas de webhook",
	"whatsapp-codigos":        "códigos de verificação do WhatsApp",
}

// nomesDasTarefas traduz o rótulo técnico da rotina para a tela e o alerta.
var nomesDasTarefas = map[string]string{
	"acesso: gravação do modo sombra":          "Registro do modo sombra de acesso",
	"acessolog: gravação da fila":              "Gravação da trilha de acesso",
	"acessolog: partições e âncoras":           "Manutenção da trilha de acesso",
	"agenda: lembretes":                        "Lembretes da agenda",
	"mensalidades: rodada":                     "Cobrança das mensalidades",
	"mensalidades: conciliação":                "Conferência das mensalidades com o Asaas",
	"antecipação parcial: conta vencida":       "Antecipações com conta vencida",
	"aprovações: prazos":                       "Prazos de aprovações",
	"avisos: rodada":                           "Avisos por e-mail",
	"bancos api: rodada":                       "Integração com os bancos",
	"canais: rodada":                           "Canais de venda",
	"cartões: rodada":                          "Sincronização dos cartões",
	"console: fim dos acessos de suporte":      "Encerramento dos acessos de suporte",
	"console: domínio":                         "Conferência do domínio e dos certificados",
	"console: status público":                  "Status público",
	"console: tamanho por empresa":             "Medição do espaço por empresa",
	"console: versões novas":                   "Conferência de versões novas",
	"crm: cadências":                           "Cadências do CRM",
	"delegações: avisos":                       "Avisos de delegações",
	"dfe: consulta agendada":                   "Consulta de documentos na Sefaz",
	"estoque: lista de espera":                 "Lista de espera do estoque",
	"eventos: despacho":                        "Despacho de eventos",
	"eventos: varredura por tempo":             "Conferência de prazos e vencimentos",
	"exportação da empresa: limpeza":           "Limpeza das exportações de empresas",
	"google agenda":                            "Sincronização com o Google Agenda",
	"horário de acesso: encerramento":          "Encerramento por horário de acesso",
	"liberacao: gravação das observações":      "Registro do uso dos serviços do plano",
	"marketing: fila":                          "Envio das campanhas de marketing",
	"marketing: jornadas":                      "Jornadas de marketing",
	"mensageria: arquivos por baixar":          "Arquivos das mensagens",
	"mensageria: envio":                        "Envio de mensagens",
	"mensageria: limpeza":                      "Limpeza das mensagens",
	"mercado pago: rodada":                     "Integração com o Mercado Pago",
	"notificacoes: e-mail":                     "Notificações por e-mail",
	"pacote do contador: rodada":               "Pacote do contador",
	"resumo diário":                            "Resumo diário das empresas",
	"seguranca: anomalias":                     "Detecção de anomalias de acesso",
	"seguranca: bases das anomalias":           "Referências da detecção de anomalias",
	"seguranca: emergências":                   "Acessos de emergência",
	"telegram: webhook da plataforma":          "Registro do endereço do Telegram",
	"console: conferência das publicações":     "Conferência das publicações",
	"assistente: pulso do fluxo":               "Acompanhamento das respostas do assistente",
	"atendente: limpeza do estado da conversa": "Limpeza das conversas do atendente",
	"console: coleta":                          "Coletor de métricas da VPS",
	"entregas: retomar avisos de saída":        "Reenvio dos avisos de saída para entrega",
	"reconciliar limites":                      "Conferência dos limites de acesso",
	"relatórios agendados":                     "Envio dos relatórios agendados",
}

func nomeDaTarefa(rotulo string) string {
	if n, ok := nomesDasTarefas[rotulo]; ok {
		return n
	}
	if r, ok := strings.CutPrefix(rotulo, "retencao: "); ok {
		if n, ok := nomesDasRetencoes[r]; ok {
			return "Retenção de dados: " + n
		}
	}
	return "Rotina «" + rotulo + "»"
}

type rotinaProgramada struct {
	iniciada, gravada time.Time
	atraso, intervalo time.Duration
}

// lembrar guarda a rotina na memória deste servidor e diz se é hora de gravar a execução.
func (s *Service) lembrar(r jobs.Rotina, agora time.Time, executou bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rotinas == nil {
		s.rotinas = map[string]*rotinaProgramada{}
	}
	v := s.rotinas[r.Rotulo]
	if v == nil || !executou {
		v = &rotinaProgramada{iniciada: agora, atraso: r.AtrasoInicial, intervalo: r.Intervalo}
		s.rotinas[r.Rotulo] = v
	}
	if !executou {
		return true
	}
	if d := agora.Sub(v.gravada); d >= 0 && d < gravacaoDeTarefaEm {
		return false
	}
	v.gravada = agora
	return true
}

// Programada anota que a rotina foi iniciada neste servidor. A primeira data fica: reiniciar não zera o prazo.
func (s *Service) Programada(ctx context.Context, r jobs.Rotina) {
	agora := s.Now()
	s.lembrar(r, agora, false)
	s.gravarTarefa(ctx, `INSERT INTO plataforma_tarefas (nome, registrada_em) VALUES ($1, $2) ON CONFLICT (nome) DO NOTHING`, r.Rotulo, agora)
}

// Executada anota que a rotina concluiu uma rodada, com ou sem erro: a falha tem o próprio alerta.
func (s *Service) Executada(ctx context.Context, r jobs.Rotina) {
	agora := s.Now()
	if !s.lembrar(r, agora, true) {
		return
	}
	s.gravarTarefa(ctx, `INSERT INTO plataforma_tarefas (nome, registrada_em, ultima_em) VALUES ($1, $2, $2)
		ON CONFLICT (nome) DO UPDATE SET ultima_em = EXCLUDED.ultima_em`, r.Rotulo, agora)
}

func (s *Service) gravarTarefa(ctx context.Context, sql, nome string, em time.Time) {
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, nome, em)
		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "console: registro da tarefa", "rotina", nome, "err", err)
	}
}

// atrasada diz se passou o prazo desde a referência (última execução ou primeiro registro). Logo depois de uma subida há uma
// carência, para a rotina ter tempo de fazer a primeira rodada.
func atrasada(v rotinaProgramada, referencia, agora time.Time, folga time.Duration) bool {
	return agora.Sub(referencia) > folga && agora.Sub(v.iniciada) > min(v.atraso, time.Hour)+min(folga, folgaMinimaTarefa)
}

// tarefasDoServidor confere as rotinas programadas: devolve as que passaram do prazo, os nomes das que passaram mas ainda estão
// na carência da subida (o alerta já aberto continua) e, para a coleta, desde quando ela é cobrada sem nenhuma amostra gravada
// (zero: não há atraso a cobrar).
func (s *Service) tarefasDoServidor(ctx context.Context, tx pgx.Tx, semAmostra bool) (atrasadas []TarefaAgendada, naCarencia []string, coletaDesde time.Time, err error) {
	agora := s.Now()
	s.mu.Lock()
	vistas := map[string]rotinaProgramada{}
	for nome, v := range s.rotinas {
		vistas[nome] = *v
	}
	s.mu.Unlock()
	if len(vistas) == 0 {
		return nil, nil, coletaDesde, nil
	}
	type registro struct {
		desde  time.Time
		ultima *time.Time
	}
	gravadas := map[string]registro{}
	rows, err := tx.Query(ctx, `SELECT nome, registrada_em, ultima_em FROM plataforma_tarefas`)
	if err != nil {
		return nil, nil, coletaDesde, err
	}
	defer rows.Close()
	for rows.Next() {
		var nome string
		var r registro
		if err := rows.Scan(&nome, &r.desde, &r.ultima); err != nil {
			return nil, nil, coletaDesde, err
		}
		gravadas[nome] = r
	}
	if err := rows.Err(); err != nil {
		return nil, nil, coletaDesde, err
	}
	for _, rotulo := range slices.Sorted(maps.Keys(vistas)) {
		v := vistas[rotulo]
		g, ok := gravadas[rotulo]
		if !ok {
			g.desde = v.iniciada
		}
		if rotulo == rotuloDaColeta {
			if semAmostra && atrasada(v, g.desde, agora, folgaColeta) {
				coletaDesde = g.desde
			}
			continue
		}
		referencia, detalhe := g.desde, "Nenhuma execução registrada desde "+br.DataHoraBREm(g.desde)+"."
		if g.ultima != nil {
			referencia, detalhe = *g.ultima, "Última execução em "+br.DataHoraBREm(*g.ultima)+"."
		}
		folga := max(2*v.intervalo, folgaMinimaTarefa)
		if atrasada(v, referencia, agora, folga) {
			atrasadas = append(atrasadas, TarefaAgendada{Nome: nomeDaTarefa(rotulo), Detalhe: detalhe, UltimaEm: g.ultima, Situacao: "atencao", atraso: detalhe})
		} else if agora.Sub(referencia) > folga {
			naCarencia = append(naCarencia, nomeDaTarefa(rotulo))
		}
	}
	return atrasadas, naCarencia, coletaDesde, nil
}
