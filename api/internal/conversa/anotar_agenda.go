package conversa

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/agenda"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// AG-10: «Anotar rápido» da Agenda. A frase livre vira um RASCUNHO do item (tipo, título, dia e hora, cliente achado pelo nome) para a
// pessoa conferir e salvar. Reaproveita o interpretador local pt-BR do CO-02 (InterpretarModulo: mesma leitura de datas, sem IA e sem
// custo) e a busca de cadastros da Conversa. Nada é gravado aqui: salvar é POST /v1/agenda/itens, pelo toque da pessoa.

type AnotarAgendaInput struct {
	Texto string `json:"texto" minLength:"1" maxLength:"300" doc:"A anotação em linguagem natural, ex.: «reunião sexta 15h com Maria»"`
}

type RascunhoCliente struct {
	ID      uuid.UUID `json:"id"`
	Nome    string    `json:"nome"`
	Detalhe string    `json:"detalhe" doc:"CPF/CNPJ e cidade, para distinguir nomes parecidos"`
}

// RascunhoAgenda é o que o interpretador entendeu. Nada foi salvo.
type RascunhoAgenda struct {
	Entendido    bool              `json:"entendido" doc:"Falso: o texto não gerou um item (não há o que anotar)"`
	Tipo         string            `json:"tipo" doc:"compromisso, tarefa, lembrete ou retorno; vazio quando não entendeu"`
	Titulo       string            `json:"titulo"`
	Inicio       string            `json:"inicio" doc:"AAAA-MM-DDTHH:MM:SS-03:00, ou AAAA-MM-DD quando dia_todo; vazio quando o texto não informa quando"`
	DiaTodo      bool              `json:"dia_todo"`
	SemQuando    bool              `json:"sem_quando" doc:"O texto não informa o dia nem a hora: o usuário escolhe antes de salvar"`
	TermoCliente string            `json:"termo_cliente" doc:"O nome citado depois de «com» ou «cliente»"`
	Cliente      *RascunhoCliente  `json:"cliente" doc:"Cliente localizado pelo nome (único, ou nome idêntico)"`
	Candidatos   []RascunhoCliente `json:"candidatos" doc:"Mais de um cliente com esse nome: a pessoa escolhe"`
	Avisos       []string          `json:"avisos"`
}

// AnotarAgenda interpreta a anotação (hora de Brasília) e procura o cliente citado.
func (s *Service) AnotarAgenda(ctx context.Context, in AnotarAgendaInput) (RascunhoAgenda, error) {
	if err := perms.Require(ctx, agenda.PermVer); err != nil {
		return RascunhoAgenda{}, err
	}
	return s.anotarAgenda(ctx, in.Texto, time.Now().In(br.Fuso))
}

func (s *Service) anotarAgenda(ctx context.Context, texto string, agora time.Time) (RascunhoAgenda, error) {
	out := RascunhoAgenda{Candidatos: []RascunhoCliente{}, Avisos: []string{}}
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return out, apperr.Invalid(map[string]string{"texto": "Informe o que deseja registrar."})
	}
	tipo, c := rascunhoDe(texto, agora)
	if c == nil {
		out.Avisos = append(out.Avisos, "Não foi possível entender. Informe o que e quando, ex.: «reunião sexta 15h com Maria».")
		return out, nil
	}
	out.Entendido, out.Tipo, out.Titulo, out.Inicio, out.DiaTodo, out.SemQuando = true, tipo, c.Titulo, c.Inicio, c.DiaTodo, c.SemQuando
	if c.SemQuando {
		out.Avisos = append(out.Avisos, "Dia e hora não identificados: selecione antes de salvar.")
	}
	out.TermoCliente = clienteCitado(c.Titulo)
	if out.TermoCliente != "" {
		escolhido, lista, err := s.acharPessoa(ctx, cadastros.Cliente, out.TermoCliente)
		switch {
		case err != nil:
			// Sem permissão de ver clientes (ou falha da busca): o rascunho segue sem o vínculo.
			if ap, ok := apperr.As(err); !ok || ap.Kind != apperr.KindForbidden {
				return RascunhoAgenda{}, err
			}
			out.Avisos = append(out.Avisos, "Você não tem permissão para buscar clientes: selecione o cliente manualmente.")
		case len(lista) == 0:
			out.Avisos = append(out.Avisos, "Nenhum cliente encontrado com «"+out.TermoCliente+"».")
		case escolhido != nil:
			out.Cliente = &RascunhoCliente{ID: escolhido.ID, Nome: escolhido.Nome, Detalhe: strings.TrimSpace(escolhido.DocumentoFormatado + " " + escolhido.Cidade)}
		default:
			for _, p := range lista {
				out.Candidatos = append(out.Candidatos, RascunhoCliente{ID: p.ID, Nome: p.Nome, Detalhe: strings.TrimSpace(p.DocumentoFormatado + " " + p.Cidade)})
			}
			aviso := "Há mais de um cliente para «" + out.TermoCliente + "»: escolha qual."
			if len(lista) == 1 {
				aviso = "Há um cliente semelhante a «" + out.TermoCliente + "»: confirme se é este."
			}
			out.Avisos = append(out.Avisos, aviso)
		}
	}
	if tipo == agenda.TipoRetorno && out.Cliente == nil {
		out.Avisos = append(out.Avisos, "O retorno precisa de um cliente: escolha antes de salvar.")
	}
	return out, nil
}

// rascunhoDe lê o texto como item da agenda. Sem palavra de comando («reunião», «tarefa», «lembrete»…), vale como compromisso
// («amanhã 9h dentista»); «retorno» e «ligar» viram retorno ao cliente.
func rascunhoDe(texto string, agora time.Time) (string, *CmdModulo) {
	f := novaFrase(texto)
	if len(f.n) == 0 {
		return "", nil
	}
	tipo := ""
	switch f.n[0] {
	case "retorno", "retornar", "ligar", "ligue":
		tipo = agenda.TipoRetorno
		texto = "tarefa " + texto
	}
	if c := InterpretarModulo(texto, agora); c != nil && c.Modulo == ModAgenda {
		return tipoDoComando(tipo, c.Acao), c
	}
	if c := InterpretarModulo("compromisso "+texto, agora); c != nil && c.Modulo == ModAgenda {
		return tipoDoComando(tipo, c.Acao), c
	}
	return "", nil
}

func tipoDoComando(forcado, acao string) string {
	if forcado != "" {
		return forcado
	}
	return map[string]string{"compromisso": agenda.TipoCompromisso, "tarefa": agenda.TipoTarefa, "lembrete": agenda.TipoLembrete}[acao]
}

// clienteCitado devolve o nome que vem depois do último «com» ou «cliente» do título («Reunião com Maria Souza» → «Maria Souza»).
func clienteCitado(titulo string) string {
	p := strings.Fields(titulo)
	n := strings.Fields(normalizar(titulo))
	if len(p) != len(n) {
		return ""
	}
	for i := len(n) - 2; i >= 0; i-- {
		if n[i] == "com" || n[i] == "cliente" {
			return strings.Trim(strings.Join(p[i+1:], " "), " ,.;-")
		}
	}
	return ""
}

func (s *Service) registrarAnotarAgenda(api huma.API, tag []string) {
	huma.Register(api, huma.Operation{OperationID: "anotar-agenda-rascunho", Method: http.MethodPost, Path: "/agenda/anotar-rapido", Summary: "Transformar uma anotação em texto livre em rascunho de item da Agenda (nada é salvo)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body AnotarAgendaInput }) (*struct{ Body RascunhoAgenda }, error) {
			o, err := s.AnotarAgenda(ctx, in.Body)
			return &struct{ Body RascunhoAgenda }{o}, httpapi.Err(ctx, err)
		})
}
