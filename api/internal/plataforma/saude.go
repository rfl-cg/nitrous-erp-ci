package plataforma

// ---------- Saúde dos clientes (CD-38) ----------
// Nota de 0 a 100 por empresa em teste ou ativa: começa em 100 e perde pontos por motivo. As regras saem daqui para a tela, para
// o que está escrito ser o que se calcula. Só contagens e datas: nenhum dado de cliente das empresas. Pagamento não entra enquanto
// não houver cobrança.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/texto"
)

const (
	notaBoa       = 70 // acima disto: saudável
	notaDeRisco   = 40 // abaixo disto: em risco
	altaDeUso     = 50 // % de crescimento que indica oferta de plano
	quedaGrave    = 70
	semAcessoDias = 7
	semAcessoMais = 14
	testeVenceEm  = 3
	clienteNovoEm = 30
	certPerto     = 15
	certAviso     = 30
	erroDeFilaEm  = 7 // dias: o erro mais antigo que isso deixa de pesar na nota
)

const (
	acaoLigacao     = "Ligação"
	acaoImplantacao = "Ajuda na implantação"
	acaoChamado     = "Responder ao chamado"
	acaoAviso       = "Aviso"
	acaoOferta      = "Oferta de plano"
	acaoRetorno     = "Retorno agendado"
)

// RegraDeSaude é uma linha das regras da nota, como a tela mostra.
type RegraDeSaude struct {
	Motivo string `json:"motivo"`
	Pontos int    `json:"pontos" doc:"Pontos descontados"`
}

type regra struct {
	pontos int
	texto  string
}

var (
	regraParou     = regra{40, "Uso do sistema parado nos últimos 14 dias"}
	regraQuedaMais = regra{30, "Queda de uso de 70% ou mais em 14 dias"}
	regraQueda     = regra{20, "Queda de uso de 40% a 69% em 14 dias"}
	regraSemAcesso = regra{20, "Sem acesso há mais de 14 dias, ou nunca acessado"}
	regraPouco     = regra{10, "Sem acesso há 8 a 14 dias"}
	regraSemVenda  = regra{20, "Sem primeira venda (em teste ou com menos de 30 dias de cadastro)"}
	regraTeste     = regra{15, "Teste encerrado ou a encerrar em até 3 dias"}
	regraCertFim   = regra{25, "Certificado digital vencido"}
	regraCert15    = regra{15, "Certificado digital a vencer em até 15 dias"}
	regraCert30    = regra{5, "Certificado digital a vencer em 16 a 30 dias"}
	regraWhatsApp  = regra{15, "WhatsApp desconectado"}
	regraChamado   = regra{10, "Chamado de suporte aguardando resposta"}
	regraIntegra   = regra{10, "Integração parada"}
	regraFila      = regra{10, "Itens com erro nas filas nos últimos 7 dias"}
)

var regrasDeSaude = []regra{regraParou, regraQuedaMais, regraQueda, regraSemAcesso, regraPouco, regraSemVenda, regraTeste,
	regraCertFim, regraCert15, regraCert30, regraWhatsApp, regraChamado, regraIntegra, regraFila}

// sinais é o que se sabe de uma empresa na hora da nota.
type sinais struct {
	situacao         string
	criada           time.Time
	testeAte         *time.Time
	ultimoAcesso     *time.Time
	usoAtual, usoAnt int64
	temBase          bool // há janela anterior para comparar
	temVenda         bool
	certificadoAte   *time.Time // o que vence primeiro
	whatsappCaiu     bool
	chamadoAberto    bool
	integracaoParada bool
	filaComErro      bool
	contatoHoje      bool
	proximoContato   string // AAAA-MM-DD do contato mais recente
}

type notaDeSaude struct {
	nota    int
	motivos []string
	acao    string
	hoje    bool
}

// diasDesde conta dias de calendário de Brasília entre duas horas.
func diasDesde(de, ate time.Time) int {
	a, _ := time.Parse(time.DateOnly, br.DataEm(de))
	b, _ := time.Parse(time.DateOnly, br.DataEm(ate))
	return int(b.Sub(a).Hours() / 24)
}

func faixaDaNota(n int) string {
	switch {
	case n > notaBoa:
		return "boa"
	case n < notaDeRisco:
		return "risco"
	}
	return "atencao"
}

func calcularSaude(x sinais, agora time.Time) notaDeSaude {
	type motivo struct {
		pontos      int
		texto, acao string
	}
	var ms []motivo
	add := func(r regra, txt, acao string) { ms = append(ms, motivo{r.pontos, txt, acao}) }

	queda := 0
	if x.temBase && x.usoAnt > 0 {
		queda = int((x.usoAnt - x.usoAtual) * 100 / x.usoAnt)
		switch {
		case x.usoAtual == 0:
			add(regraParou, "Uso do sistema parado há 14 dias", acaoLigacao)
		case queda >= quedaGrave:
			add(regraQuedaMais, fmt.Sprintf("Uso em queda de %d%%", queda), acaoLigacao)
		case queda >= quedaDeRisco:
			add(regraQueda, fmt.Sprintf("Uso em queda de %d%%", queda), acaoLigacao)
		}
	}
	idade := diasDesde(x.criada, agora)
	// quem parou há tanto tempo que não sobrou atividade nas duas janelas não tem base de comparação, e continua parado
	if !x.temBase && x.usoAtual == 0 && idade >= 2*janelaRisco && (x.ultimoAcesso == nil || diasDesde(*x.ultimoAcesso, agora) > semAcessoMais) {
		add(regraParou, "Uso do sistema parado há 14 dias", acaoLigacao)
	}
	switch {
	case x.ultimoAcesso == nil:
		add(regraSemAcesso, "Nenhum acesso ao sistema", acaoLigacao)
	case diasDesde(*x.ultimoAcesso, agora) > semAcessoMais:
		add(regraSemAcesso, fmt.Sprintf("Sem acesso há %d dias", diasDesde(*x.ultimoAcesso, agora)), acaoLigacao)
	case diasDesde(*x.ultimoAcesso, agora) > semAcessoDias:
		add(regraPouco, fmt.Sprintf("Sem acesso há %d dias", diasDesde(*x.ultimoAcesso, agora)), acaoLigacao)
	}
	if !x.temVenda && (x.situacao == "teste" || idade < clienteNovoEm) {
		add(regraSemVenda, "Sem primeira venda", acaoImplantacao)
	}
	if x.situacao == "teste" && x.testeAte != nil {
		switch d := diasDesde(agora, *x.testeAte); {
		case x.testeAte.Before(agora):
			add(regraTeste, "Teste encerrado", acaoLigacao)
		case d == 0:
			add(regraTeste, "Teste vence hoje", acaoImplantacao)
		case d <= testeVenceEm:
			add(regraTeste, "Teste vence em "+texto.Plural(d, "dia", "dias"), acaoImplantacao)
		}
	}
	if x.certificadoAte != nil {
		switch d := diasDesde(agora, *x.certificadoAte); {
		case x.certificadoAte.Before(agora):
			add(regraCertFim, "Certificado digital vencido", acaoAviso)
		case d <= certPerto:
			add(regraCert15, "Certificado digital vence em "+texto.Plural(d, "dia", "dias"), acaoAviso)
		case d <= certAviso:
			add(regraCert30, "Certificado digital vence em "+texto.Plural(d, "dia", "dias"), acaoAviso)
		}
	}
	if x.whatsappCaiu {
		add(regraWhatsApp, "WhatsApp desconectado", acaoAviso)
	}
	if x.chamadoAberto {
		add(regraChamado, "Chamado de suporte aguardando resposta", acaoChamado)
	}
	if x.integracaoParada {
		add(regraIntegra, "Integração parada", acaoAviso)
	}
	if x.filaComErro {
		add(regraFila, "Itens com erro nas filas", acaoAviso)
	}
	slices.SortStableFunc(ms, func(a, b motivo) int { return cmp.Compare(b.pontos, a.pontos) })

	out := notaDeSaude{nota: 100, motivos: []string{}}
	for _, m := range ms {
		out.nota -= m.pontos
		out.motivos = append(out.motivos, m.texto)
	}
	out.nota = max(out.nota, 0)
	if len(ms) > 0 {
		out.acao = ms[0].acao
	}
	oportunidade := out.nota > notaBoa && x.temBase && x.usoAnt > 0 && (x.usoAtual-x.usoAnt)*100/x.usoAnt >= altaDeUso
	if oportunidade {
		out.motivos = append(out.motivos, fmt.Sprintf("Uso em crescimento de %d%%", (x.usoAtual-x.usoAnt)*100/x.usoAnt))
		if out.acao == "" {
			out.acao = acaoOferta
		}
	}
	hoje := br.DataEm(agora)
	vence := x.proximoContato != "" && x.proximoContato <= hoje
	if vence && out.acao == "" {
		out.acao = acaoRetorno
	}
	// hoje: quem tem motivo baixo o bastante, oportunidade ou retorno vencido; contato já feito hoje ou marcado adiante sai
	out.hoje = !x.contatoHoje && x.proximoContato <= hoje && (out.nota <= notaBoa || oportunidade || vence)
	return out
}

type ClienteSaude struct {
	EmpresaID       uuid.UUID  `json:"empresa_id"`
	Empresa         string     `json:"empresa"`
	Situacao        string     `json:"situacao" enum:"teste,ativa"`
	CriadaEm        time.Time  `json:"criada_em"`
	Nota            int        `json:"nota" doc:"0 a 100"`
	Faixa           string     `json:"faixa" enum:"boa,atencao,risco"`
	Motivos         []string   `json:"motivos"`
	UltimoAcesso    *time.Time `json:"ultimo_acesso,omitempty"`
	ProximaAcao     string     `json:"proxima_acao,omitempty"`
	UltimoContatoEm *time.Time `json:"ultimo_contato_em,omitempty"`
	ProximoContato  string     `json:"proximo_contato,omitempty" doc:"AAAA-MM-DD"`
}

type ContagemDeSaude struct {
	Hoje  int `json:"hoje"`
	Risco int `json:"risco"`
	Todos int `json:"todos"`
}

type SaudeDosClientes struct {
	Items    []ClienteSaude  `json:"items"`
	Total    int             `json:"total"`
	Page     int             `json:"page"`
	PerPage  int             `json:"per_page"`
	Contagem ContagemDeSaude `json:"contagem"`
	Regras   []RegraDeSaude  `json:"regras"`
}

type ContatoEntrada struct {
	ID             *uuid.UUID `json:"id,omitempty" doc:"Identificador gerado pela tela: repetir o envio não grava duas vezes"`
	Resumo         string     `json:"resumo" minLength:"10" maxLength:"1000"`
	ProximoContato string     `json:"proximo_contato,omitempty" format:"date" doc:"AAAA-MM-DD"`
}

type ContatoComEmpresa struct {
	ID             uuid.UUID `json:"id"`
	Resumo         string    `json:"resumo"`
	ProximoContato string    `json:"proximo_contato,omitempty"`
	Autor          string    `json:"autor"`
	CriadoEm       time.Time `json:"criado_em"`
}

// SaudeDosClientes lista as empresas pela nota, da mais baixa para a mais alta.
func (s *Service) SaudeDosClientes(ctx context.Context, p httpapi.ListParams, filtro string) (SaudeDosClientes, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return SaudeDosClientes{}, err
	}
	todos, err := s.saudeDeTodos(ctx)
	if err != nil {
		return SaudeDosClientes{}, err
	}
	j := db.NovaJanela(p.Page, p.PerPage, 50, 0)
	out := SaudeDosClientes{Items: []ClienteSaude{}, Page: j.Page, PerPage: j.Per, Regras: []RegraDeSaude{}}
	for _, r := range regrasDeSaude {
		out.Regras = append(out.Regras, RegraDeSaude{Motivo: r.texto, Pontos: r.pontos})
	}
	termo := busca.Norm(trim(p.Q))
	var lista []ClienteSaude
	for _, c := range todos {
		out.Contagem.Todos++
		if c.hoje {
			out.Contagem.Hoje++
		}
		if c.Faixa == "risco" {
			out.Contagem.Risco++
		}
		if (filtro == "hoje" && !c.hoje) || (filtro == "risco" && c.Faixa != "risco") || (termo != "" && !strings.Contains(busca.Norm(c.Empresa), termo)) {
			continue
		}
		lista = append(lista, c.ClienteSaude)
	}
	slices.SortFunc(lista, func(a, b ClienteSaude) int {
		var n int
		switch p.Sort {
		case "empresa":
			n = cmp.Compare(strings.ToLower(a.Empresa), strings.ToLower(b.Empresa))
		case "ultimo_acesso":
			n = horaOuZero(a.UltimoAcesso).Compare(horaOuZero(b.UltimoAcesso))
		default:
			n = cmp.Compare(a.Nota, b.Nota)
		}
		if p.Order == "desc" {
			n = -n
		}
		return cmp.Or(n, cmp.Compare(strings.ToLower(a.Empresa), strings.ToLower(b.Empresa)), cmp.Compare(a.EmpresaID.String(), b.EmpresaID.String()))
	})
	out.Total = len(lista)
	if de := j.Offset(); de < len(lista) {
		//texto:ok fatia de ClienteSaude (ROB-33b: não é texto)
		out.Items = lista[de:min(de+out.PerPage, len(lista))]
	}
	s.auditarLeitura(ctx, d, "clientes")
	return out, nil
}

func horaOuZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

type clienteCalculado struct {
	ClienteSaude
	hoje bool
}

func (s *Service) saudeDeTodos(ctx context.Context) ([]clienteCalculado, error) {
	agora := s.Now()
	por := map[uuid.UUID]*sinais{}
	nomes := map[uuid.UUID]string{}
	ultimoContato := map[uuid.UUID]time.Time{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// de cada leitura só interessa a empresa que entrou na primeira
		ler := func(q string, linha func(pgx.Rows) error, args ...any) error {
			rows, err := tx.Query(ctx, q, args...) // x:ok sql: só os textos constantes desta função
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				if err := linha(rows); err != nil {
					return err
				}
			}
			return rows.Err()
		}
		marcar := func(q string, marca func(*sinais), args ...any) error {
			return ler(q, func(r pgx.Rows) error {
				var id uuid.UUID
				if err := r.Scan(&id); err != nil {
					return err
				}
				if x := por[id]; x != nil {
					marca(x)
				}
				return nil
			}, args...)
		}
		if err := ler(`SELECT id, nome, situacao, created_at, teste_ate FROM app_console_tenants() WHERE situacao IN ('teste', 'ativa')`, func(r pgx.Rows) error {
			var id uuid.UUID
			var nome string
			x := &sinais{}
			if err := r.Scan(&id, &nome, &x.situacao, &x.criada, &x.testeAte); err != nil {
				return err
			}
			por[id], nomes[id] = x, nome
			return nil
		}); err != nil {
			return err
		}
		if err := ler(`SELECT tenant_id, ultimo_acesso, chamados_abertos, tem_venda, certificado_ate, fila_com_erro FROM app_console_saude($1)`, func(r pgx.Rows) error {
			var id uuid.UUID
			var ultimo, certificado *time.Time
			var abertos int
			var venda, fila bool
			if err := r.Scan(&id, &ultimo, &abertos, &venda, &certificado, &fila); err != nil {
				return err
			}
			if x := por[id]; x != nil {
				x.ultimoAcesso, x.chamadoAberto, x.temVenda, x.certificadoAte, x.filaComErro = ultimo, abertos > 0, venda, certificado, fila
			}
			return nil
		}, agora.AddDate(0, 0, -erroDeFilaEm)); err != nil {
			return err
		}
		if err := ler(`SELECT empresa_id, atual, anterior, ultima_em FROM app_console_uso_empresas($1)`, func(r pgx.Rows) error {
			var id uuid.UUID
			var atual, ant int64
			var ultima *time.Time
			if err := r.Scan(&id, &atual, &ant, &ultima); err != nil {
				return err
			}
			x := por[id]
			if x == nil {
				return nil
			}
			x.usoAtual, x.usoAnt = atual, ant
			x.temBase = temBaseDeUso(infoEmpresa{Criada: x.criada}, ant, agora)
			// quem segue conectado não faz login de novo: a atividade também é acesso
			if ultima != nil && (x.ultimoAcesso == nil || ultima.After(*x.ultimoAcesso)) {
				x.ultimoAcesso = ultima
			}
			return nil
		}, janelaRisco); err != nil {
			return err
		}
		if err := marcar(`SELECT tenant_id FROM app_console_whatsapp_numeros($1) WHERE ativo AND situacao = 'desconectado'`,
			func(x *sinais) { x.whatsappCaiu = true }, agora); err != nil {
			return err
		}
		if err := marcar(`SELECT empresa_id FROM plataforma_deteccoes WHERE item = $1 AND resolvido_em IS NULL AND empresa_id IS NOT NULL`,
			func(x *sinais) { x.integracaoParada = true }, itemIntegracao); err != nil {
			return err
		}
		return ler(`SELECT DISTINCT ON (empresa_id) empresa_id, criado_em, coalesce(to_char(proximo_contato, 'YYYY-MM-DD'), '')
			FROM plataforma_contatos ORDER BY empresa_id, criado_em DESC, id DESC`, func(r pgx.Rows) error {
			var id uuid.UUID
			var em time.Time
			var proximo string
			if err := r.Scan(&id, &em, &proximo); err != nil {
				return err
			}
			if x := por[id]; x != nil {
				x.contatoHoje, x.proximoContato = br.DataEm(em) == br.DataEm(agora), proximo
				ultimoContato[id] = em
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	out := make([]clienteCalculado, 0, len(por))
	for id, x := range por {
		n := calcularSaude(*x, agora)
		c := clienteCalculado{hoje: n.hoje, ClienteSaude: ClienteSaude{EmpresaID: id, Empresa: nomes[id], Situacao: x.situacao, CriadaEm: x.criada,
			Nota: n.nota, Faixa: faixaDaNota(n.nota), Motivos: n.motivos, UltimoAcesso: x.ultimoAcesso, ProximaAcao: n.acao, ProximoContato: x.proximoContato}}
		if em, ok := ultimoContato[id]; ok {
			c.UltimoContatoEm = &em
		}
		out = append(out, c)
	}
	return out, nil
}

// empresaDoContato confere que a empresa existe e devolve o nome.
func empresaDoContato(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var nome string
	err := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, id).Scan(&nome)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", naoEncontrado()
	}
	return nome, err
}

// ContatosDaEmpresa é o histórico, do mais recente ao mais antigo.
func (s *Service) ContatosDaEmpresa(ctx context.Context, empresa uuid.UUID, p httpapi.ListParams) (httpapi.Page[ContatoComEmpresa], error) {
	j := db.NovaJanela(p.Page, p.PerPage, 20, 0)
	out := httpapi.Page[ContatoComEmpresa]{Items: []ContatoComEmpresa{}, Page: j.Page, PerPage: j.Per}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if _, err := empresaDoContato(ctx, tx, empresa); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_contatos WHERE empresa_id = $1`, empresa).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, resumo, coalesce(to_char(proximo_contato, 'YYYY-MM-DD'), ''), autor_email, criado_em
			FROM plataforma_contatos WHERE empresa_id = $1 ORDER BY criado_em DESC, id DESC`+j.SQL(), empresa)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ContatoComEmpresa
			if err := rows.Scan(&c.ID, &c.Resumo, &c.ProximoContato, &c.Autor, &c.CriadoEm); err != nil {
				return err
			}
			out.Items = append(out.Items, c)
		}
		return rows.Err()
	})
	if err == nil {
		s.auditarLeituraDe(ctx, d, "clientes.contatos", empresa, nil)
	}
	return out, err
}

// RegistrarContato guarda a anotação no histórico da empresa.
func (s *Service) RegistrarContato(ctx context.Context, empresa uuid.UUID, in ContatoEntrada) (ContatoComEmpresa, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ContatoComEmpresa{}, err
	}
	agora := s.Now()
	f := apperr.Fields{}
	resumo := trim(in.Resumo)
	if n := len([]rune(resumo)); n < 10 || n > 1000 {
		f.Add("resumo", "Informe o resumo do contato com 10 a 1.000 caracteres.")
	}
	var proximo *string
	if in.ProximoContato != "" {
		if _, err := time.Parse(time.DateOnly, in.ProximoContato); err != nil || in.ProximoContato < br.DataEm(agora) {
			f.Add("proximo_contato", "Informe uma data igual ou posterior a hoje.")
		}
		proximo = &in.ProximoContato
	}
	if err := f.Err(); err != nil {
		return ContatoComEmpresa{}, err
	}
	id := uuid.Must(uuid.NewV7())
	if in.ID != nil && *in.ID != uuid.Nil {
		id = *in.ID
	}
	out := ContatoComEmpresa{ID: id, Resumo: resumo, ProximoContato: in.ProximoContato, Autor: d.Email, CriadoEm: agora}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		nome, err := empresaDoContato(ctx, tx, empresa)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_contatos (id, empresa_id, resumo, proximo_contato, autor_id, autor_email, criado_em)
			VALUES ($1,$2,$3,$4::date,$5,$6,$7) ON CONFLICT (id) DO NOTHING`, id, empresa, resumo, proximo, d.UserID, d.Email, agora)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 { // o mesmo envio repetido devolve o que já foi gravado
			err := tx.QueryRow(ctx, `SELECT resumo, coalesce(to_char(proximo_contato, 'YYYY-MM-DD'), ''), autor_email, criado_em
				FROM plataforma_contatos WHERE id = $1 AND empresa_id = $2`, id, empresa).Scan(&out.Resumo, &out.ProximoContato, &out.Autor, &out.CriadoEm)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.Conflict("Este identificador já foi usado em outro contato. Abra o formulário novamente.")
			}
			if err == nil && (out.Resumo != resumo || out.ProximoContato != in.ProximoContato) {
				return apperr.Conflict("Este contato já foi registrado com outro texto ou outra data. Feche o formulário e confira o histórico.")
			}
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "cliente.contato", AlvoTipo: "empresa", EmpresaID: empresa, AlvoNome: nome, Motivo: "Registro de contato com a empresa",
			Dados: map[string]any{"proximo_contato": in.ProximoContato}})
	})
	if err != nil {
		return ContatoComEmpresa{}, err
	}
	return out, nil
}
