package plataforma

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
)

// ---------- Filas e tarefas (CD-15) ----------
// Só contagens, estados e datas, por fila e por empresa (migration 0920): nunca o texto da mensagem, o destino, o corpo do webhook ou o erro.
// A única ação é «reprocessar»: devolve à fila o que ficou com erro, com motivo, e vai para a auditoria.

type filaInfo struct {
	Nome        string
	Descricao   string
	Reprocessar bool
	Porque      string // por que não dá para reprocessar daqui
}

var filasConhecidas = []filaInfo{
	{"mensagens", "Mensagens de WhatsApp e Telegram", true, ""},
	{"webhooks", "Webhooks de saída das empresas", true, ""},
	{"eventos", "Eventos internos entre módulos", true, ""},
	{"sincronizacao", "Sincronização com canais de venda", true, ""},
	{"avisos-canais", "Avisos recebidos dos canais de venda", false, "Os avisos repetidos são agrupados pelo sistema; a empresa reconecta o canal."},
	{"email-marketing", "E-mails de campanhas de marketing", false, "Um erro de envio pode ser endereço recusado: reenviar violaria a regra de supressão."},
	{"notas-lote", "Emissão de notas em lote", false, "Nota rejeitada deve ser corrigida no ERP da empresa; reemitir sem conferir pode duplicar a nota."},
}

type FilaStatus struct {
	Fila          string     `json:"fila"`
	Nome          string     `json:"nome"`
	Pendentes     int        `json:"pendentes"`
	ComErro       int        `json:"com_erro"`
	MaisAntigo    *time.Time `json:"mais_antigo_em,omitempty" doc:"O registro mais antigo ainda aguardando"`
	UltimaEm      *time.Time `json:"ultima_execucao_em,omitempty"`
	Situacao      string     `json:"situacao" enum:"ok,atencao,critico"`
	Reprocessavel bool       `json:"reprocessavel"`
	Porque        string     `json:"porque_nao,omitempty" doc:"Por que o botão de reprocessar não existe nesta fila"`
}

type FilaEmpresa struct {
	Fila      string    `json:"fila"`
	EmpresaID uuid.UUID `json:"empresa_id"`
	Empresa   string    `json:"empresa"`
	Pendentes int       `json:"pendentes"`
	ComErro   int       `json:"com_erro"`
}

type TarefaAgendada struct {
	Nome     string     `json:"nome"`
	Detalhe  string     `json:"detalhe"`
	UltimaEm *time.Time `json:"ultima_execucao_em,omitempty"`
	Situacao string     `json:"situacao" enum:"ok,atencao,critico"`
	atraso   string     // o texto do alerta; vazio: sem alerta
}

type FilasPlataforma struct {
	GeradoEm  time.Time        `json:"gerado_em"`
	Filas     []FilaStatus     `json:"filas"`
	Empresas  []FilaEmpresa    `json:"empresas" doc:"Empresas com fila aguardando ou com erro; as de mais erros primeiro (no máximo 100)"`
	Tarefas   []TarefaAgendada `json:"tarefas"`
	Pendentes int              `json:"pendentes"`
	ComErro   int              `json:"com_erro"`
	Alertas   []Alerta         `json:"alertas"`
	Nota      string           `json:"nota"`
	// naCarencia: tarefas atrasadas que ainda não são cobradas logo depois da subida
	naCarencia []string
}

const (
	esperaFilaAtencao = 15 * time.Minute
	esperaFilaCritico = time.Hour
)

func (s *Service) Filas(ctx context.Context) (FilasPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return FilasPlataforma{}, err
	}
	out, err := s.filas(ctx)
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "filas")
	return out, nil
}

// alertaFilaComErro avisa os itens parados com erro numa fila.
func alertaFilaComErro(n int, fila string) Alerta {
	return Alerta{Nivel: "atencao", Area: "empresas", Titulo: texto.Plural(n, "item", "itens") + " com erro na fila «" + fila + "»", Chave: strconv.Itoa(n) + " item(ns) com erro na fila «" + fila + "»", Detalhe: "Veja a empresa em Filas e tarefas e reprocesse com motivo."}
}

func (s *Service) filas(ctx context.Context) (FilasPlataforma, error) {
	out := FilasPlataforma{GeradoEm: s.Now(), Filas: []FilaStatus{}, Empresas: []FilaEmpresa{}, Tarefas: []TarefaAgendada{}, Alertas: []Alerta{},
		Nota: "Só contagens e datas, nunca o conteúdo das mensagens ou dos webhooks. Reprocessar devolve à fila os itens com erro."}
	por := map[string]*FilaStatus{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT fila, pendentes, com_erro, mais_antigo, ultima_execucao FROM app_console_filas()`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f FilaStatus
			if err := rows.Scan(&f.Fila, &f.Pendentes, &f.ComErro, &f.MaisAntigo, &f.UltimaEm); err != nil {
				rows.Close()
				return err
			}
			por[f.Fila] = &f
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		er, err := tx.Query(ctx, `SELECT fila, empresa_id, pendentes, com_erro FROM app_console_filas_empresas()`)
		if err != nil {
			return err
		}
		defer er.Close()
		for er.Next() {
			var x FilaEmpresa
			if err := er.Scan(&x.Fila, &x.EmpresaID, &x.Pendentes, &x.ComErro); err != nil {
				return err
			}
			e, ok := info[x.EmpresaID]
			if !ok || e.Situacao == "cancelada" {
				continue
			}
			x.Empresa = e.Nome
			out.Empresas = append(out.Empresas, x)
		}
		if err := er.Err(); err != nil {
			return err
		}
		var ultima *time.Time
		if err := tx.QueryRow(ctx, `SELECT max(coletado_em) FROM plataforma_metricas WHERE resolucao = 'min'`).Scan(&ultima); err != nil {
			return err
		}
		atrasadas, naCarencia, coletaDesde, err := s.tarefasDoServidor(ctx, tx, ultima == nil)
		if err != nil {
			return err
		}
		coletor := tarefa("Coletor de métricas da VPS", "A cada minuto: CPU, memória, disco, rede e requisições.", ultima, s.Now(), folgaColeta)
		switch {
		case ultima != nil && coletor.Situacao != "ok":
			coletor.atraso = "Última execução em " + br.DataHoraBREm(*ultima) + "."
		case !coletaDesde.IsZero():
			coletor.atraso = "Nenhuma execução registrada desde " + br.DataHoraBREm(coletaDesde) + "."
		case ultima == nil: // na carência da subida: sem amostra não há como dizer que o atraso acabou
			naCarencia = append(naCarencia, coletor.Nome)
		}
		out.naCarencia = naCarencia
		out.Tarefas = append(out.Tarefas, coletor)
		var envio *time.Time
		var cfgResumo string
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT valor FROM plataforma_config WHERE chave = 'resumo_ultimo'), '')`).Scan(&cfgResumo); err != nil {
			return err
		}
		if t, e := time.Parse(time.RFC3339, cfgResumo); e == nil {
			envio = &t
		}
		out.Tarefas = append(out.Tarefas, TarefaAgendada{Nome: "Resumo diário do console", Detalhe: "Uma vez por dia, no horário configurado.", UltimaEm: envio, Situacao: "ok"})
		out.Tarefas = append(out.Tarefas, atrasadas...)
		return nil
	})
	if err != nil {
		return out, err
	}
	agora := s.Now()
	for _, fi := range filasConhecidas {
		f := por[fi.Nome]
		if f == nil {
			f = &FilaStatus{Fila: fi.Nome}
		}
		f.Nome, f.Reprocessavel, f.Porque, f.Situacao = fi.Descricao, fi.Reprocessar, fi.Porque, "ok"
		switch {
		case f.ComErro > 0 || (f.MaisAntigo != nil && agora.Sub(*f.MaisAntigo) > esperaFilaCritico):
			f.Situacao = "critico"
		case f.MaisAntigo != nil && agora.Sub(*f.MaisAntigo) > esperaFilaAtencao:
			f.Situacao = "atencao"
		}
		out.Pendentes += f.Pendentes
		out.ComErro += f.ComErro
		out.Filas = append(out.Filas, *f)
		if f.ComErro > 0 {
			out.Alertas = append(out.Alertas, alertaFilaComErro(f.ComErro, fi.Descricao))
		}
	}
	sort.SliceStable(out.Empresas, func(i, j int) bool {
		if out.Empresas[i].ComErro != out.Empresas[j].ComErro {
			return out.Empresas[i].ComErro > out.Empresas[j].ComErro
		}
		return out.Empresas[i].Pendentes > out.Empresas[j].Pendentes
	})
	if len(out.Empresas) > 100 {
		//texto:ok fatia de FilaEmpresa (ROB-33b: não é texto)
		out.Empresas = out.Empresas[:100]
	}
	return out, nil
}

func tarefa(nome, detalhe string, ultima *time.Time, agora time.Time, tolerancia time.Duration) TarefaAgendada {
	t := TarefaAgendada{Nome: nome, Detalhe: detalhe, UltimaEm: ultima, Situacao: "ok"}
	if ultima == nil || agora.Sub(*ultima) > tolerancia {
		t.Situacao = "atencao"
	}
	return t
}

type ReprocessarEntrada struct {
	Fila      string `json:"fila" enum:"mensagens,webhooks,eventos,sincronizacao"`
	EmpresaID string `json:"empresa_id,omitempty" format:"uuid" required:"false" doc:"Vazio: todas as empresas (no máximo 500 por vez)"`
	Motivo    string `json:"motivo" minLength:"10" maxLength:"300"`
}

type ReprocessarSaida struct {
	Reprocessados int `json:"reprocessados"`
	Ignorados     int `json:"ignorados" doc:"Mortas que talvez já tenham saído (alguma tentativa chegou ao provedor) ou criadas há mais de 24 h: não são repetidas, para não enviar duas vezes ao cliente"`
}

func (s *Service) Reprocessar(ctx context.Context, in ReprocessarEntrada) (ReprocessarSaida, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ReprocessarSaida{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return ReprocessarSaida{}, err
	}
	ok := false
	for _, f := range filasConhecidas {
		if f.Nome == in.Fila && f.Reprocessar {
			ok = true
		}
	}
	if !ok {
		return ReprocessarSaida{}, apperr.Invalid(map[string]string{"fila": "Esta fila não pode ser reprocessada pelo console."})
	}
	var empresa *uuid.UUID
	if in.EmpresaID != "" {
		id, err := uuid.Parse(in.EmpresaID)
		if err != nil {
			return ReprocessarSaida{}, apperr.Invalid(map[string]string{"empresa_id": "Empresa inválida."})
		}
		empresa = &id
	}
	var out ReprocessarSaida
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		a := Acao{Nome: "fila.reprocessar", AlvoTipo: "fila", AlvoNome: in.Fila, Motivo: motivo}
		if empresa != nil {
			info, err := s.infoEmpresas(ctx, tx)
			if err != nil {
				return err
			}
			if _, ok := info[*empresa]; !ok {
				return naoEncontrado()
			}
			a.EmpresaID = *empresa
		}
		if err := tx.QueryRow(ctx, `SELECT reprocessados, ignorados FROM app_console_reprocessar($1, $2, 500)`, in.Fila, empresa).Scan(&out.Reprocessados, &out.Ignorados); err != nil {
			if db.Violou(err, db.PGParametroInvalido) {
				return apperr.Invalid(map[string]string{"fila": "Fila desconhecida."})
			}
			return err
		}
		a.Dados = map[string]any{"reprocessados": out.Reprocessados, "ignorados": out.Ignorados, "todas_as_empresas": empresa == nil}
		return s.auditarTx(ctx, tx, d, a)
	})
	return out, err
}
