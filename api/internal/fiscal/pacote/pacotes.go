package pacote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// Pacote é uma linha do histórico.
type Pacote struct {
	ID          uuid.UUID   `json:"id"`
	Mes         string      `json:"mes" doc:"AAAA-MM"`
	MesNome     string      `json:"mes_nome" doc:"Ex.: Outubro de 2026"`
	Lojas       string      `json:"lojas" doc:"«Todas», o nome da loja ou «N lojas»"`
	LojaIDs     []uuid.UUID `json:"loja_ids"`
	Todas       bool        `json:"todas_lojas"`
	Conteudo    Conteudo    `json:"conteudo"`
	Como        string      `json:"como" enum:"baixado,email,automatico"`
	Status      string      `json:"status" enum:"gerando,pronto,falhou" doc:"Da geração do ZIP"`
	Situacao    string      `json:"situacao" enum:"gerando,pronto,baixado,enviado,falhou" doc:"Situação exibida no histórico: considera o envio por e-mail"`
	Erro        string      `json:"erro"`
	Progresso   int         `json:"progresso" doc:"XML já juntados"`
	Total       int         `json:"total" doc:"XML a juntar (notas e eventos)"`
	QtdXML      int         `json:"qtd_xml"`
	QtdEventos  int         `json:"qtd_eventos"`
	Bytes       int64       `json:"bytes"`
	NomeArquivo string      `json:"nome_arquivo"`
	Disponivel  bool        `json:"arquivo_disponivel" doc:"O ZIP ainda está armazenado e pode ser baixado"`
	EmailPara   string      `json:"email_para"`
	EnvioStatus string      `json:"envio_status" enum:"enviado,falhou,"`
	EnvioErro   string      `json:"envio_erro"`
	EnviadoEm   *time.Time  `json:"enviado_em"`
	LinkExpira  *time.Time  `json:"link_expira" doc:"Data em que o link do e-mail expira (só nos pacotes grandes)"`
	AtorNome    string      `json:"ator_nome"`
	CriadoEm    time.Time   `json:"criado_em"`
}

const colunasPacote = `id, to_char(mes, 'YYYY-MM'), mes, lojas, todas_lojas, conteudo, como, status, erro, progresso, total, qtd_xml, qtd_eventos, bytes, nome_arquivo,
	arquivo <> '', email_para, coalesce(envio_status, ''), envio_erro, enviado_em, link_expira, baixado_em, ator_nome, created_at`

func lerPacote(row pgx.Row, nomes map[uuid.UUID]string) (Pacote, error) {
	var p Pacote
	var mes time.Time
	var cont []byte
	var baixadoEm *time.Time
	if err := row.Scan(&p.ID, &p.Mes, &mes, &p.LojaIDs, &p.Todas, &cont, &p.Como, &p.Status, &p.Erro, &p.Progresso, &p.Total, &p.QtdXML, &p.QtdEventos, &p.Bytes, &p.NomeArquivo,
		&p.Disponivel, &p.EmailPara, &p.EnvioStatus, &p.EnvioErro, &p.EnviadoEm, &p.LinkExpira, &baixadoEm, &p.AtorNome, &p.CriadoEm); err != nil {
		return p, err
	}
	if err := db.DecodificarJSON(cont, &p.Conteudo, "pacotes_contador.conteudo"); err != nil {
		return p, err
	}
	p.MesNome = mesPorExtenso(mes)
	p.LojaIDs = uuidsOuNil(p.LojaIDs)
	switch {
	case p.Todas:
		p.Lojas = "Todas"
	case len(p.LojaIDs) == 1:
		p.Lojas = nomes[p.LojaIDs[0]]
		if p.Lojas == "" {
			p.Lojas = "1 loja"
		}
	default:
		p.Lojas = fmt.Sprintf("%d lojas", len(p.LojaIDs))
	}
	switch {
	case p.Status == StatusGerando && time.Since(p.CriadoEm) > time.Hour:
		p.Status, p.Situacao, p.Erro = StatusFalhou, "falhou", "A geração foi interrompida. Gere o pacote novamente."
	case p.Status == StatusGerando:
		p.Situacao = "gerando"
	case p.Status == StatusFalhou || p.EnvioStatus == "falhou":
		p.Situacao = "falhou"
	case p.EnvioStatus == "enviado":
		p.Situacao = "enviado"
	case baixadoEm != nil:
		p.Situacao = "baixado"
	case p.Como == ComoBaixado:
		p.Situacao = "pronto"
	default:
		p.Situacao = "pronto"
	}
	return p, nil
}

func nomesDasLojas(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome FROM lojas`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var n string
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// EntradaPacote é o pedido de um pacote.
type EntradaPacote struct {
	Mes        string      `json:"mes" pattern:"^\\d{4}-\\d{2}$" doc:"AAAA-MM; o mês da data de emissão (e de entrada, nas notas recebidas)"`
	LojaIDs    []uuid.UUID `json:"loja_ids,omitempty" maxItems:"200" required:"false" doc:"Vazio: todas as lojas a que você tem acesso"`
	Conteudo   *Conteudo   `json:"conteudo,omitempty" required:"false" doc:"Vazio: tudo"`
	EnviarPara string      `json:"enviar_para,omitempty" required:"false" maxLength:"254" doc:"Com e-mail, o ZIP é enviado ao contador assim que ficar pronto (e o e-mail é salvo para os próximos envios)"`
	CopiaPara  string      `json:"copia_para,omitempty" required:"false" maxLength:"254" doc:"Cópia do e-mail para o solicitante"`
}

const msgSemEmail = "O envio de e-mails não está configurado. Configure em Configurações › E-mails ou baixe o ZIP e envie por conta própria."

// Gerar cria o pacote e o monta em segundo plano: o chamador acompanha pelo Obter (progresso) e baixa quando ficar pronto.
func (s *Service) Gerar(ctx context.Context, in EntradaPacote) (Pacote, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return Pacote{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "loja_ids", len(in.LojaIDs), texto.MaxLojas, "A lista de lojas") {
		return Pacote{}, f.Err()
	}
	mes, err := s.parseMes(in.Mes)
	if err != nil {
		return Pacote{}, err
	}
	c := conteudoOu(in.Conteudo)
	if err := c.valido(); err != nil {
		return Pacote{}, err
	}
	como, para, copia := ComoBaixado, strings.TrimSpace(in.EnviarPara), strings.TrimSpace(in.CopiaPara)
	if para != "" {
		if !texto.EmailValido(para) {
			return Pacote{}, apperr.Invalid(map[string]string{"enviar_para": msgEmail})
		}
		if copia != "" {
			if !texto.EmailValido(copia) {
				return Pacote{}, apperr.Invalid(map[string]string{"copia_para": msgEmail})
			}
		}
		if !s.emailDisponivel(ctx) {
			return Pacote{}, apperr.InvalidMsg(msgSemEmail)
		}
		como = ComoEmail
	}
	return s.criar(ctx, mes, in.LojaIDs, c, "manual", como, para, copia)
}

// registrar grava o pedido (a linha «gerando») na transação dada; o chamador dispara a montagem depois do commit.
// vazio: envio automático de um mês sem notas, que fica no histórico como falha e não gera nada.
func (s *Service) registrar(ctx context.Context, tx pgx.Tx, mes time.Time, lojaIDs []uuid.UUID, c Conteudo, origem, como, para string) (out Pacote, vazio bool, err error) {
	id := uuid.Must(uuid.NewV7())
	p := authctx.Atual(ctx)
	lojas, todas, err := lojasDoPacote(ctx, tx, lojaIDs)
	if err != nil {
		return out, false, err
	}
	cont, err := contar(ctx, tx, mes, lojas, todas, c)
	if err != nil {
		return out, false, err
	}
	status, erro := StatusGerando, ""
	if cont.vazio() {
		if origem == "manual" {
			return out, false, apperr.InvalidMsg("Nenhuma nota em " + nomeMes(mes) + " nas lojas escolhidas.")
		}
		// Envio automático de um mês sem notas: nada a mandar; fica no histórico para ninguém estranhar.
		status, erro, vazio = StatusFalhou, "Nenhuma nota em "+nomeMes(mes)+" nas lojas selecionadas: não há notas a enviar.", true
	}
	// Um pacote por vez por empresa.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(app_tenant()::text, 7197))`); err != nil {
		return out, false, err
	}
	var andamento int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM pacotes_contador WHERE status = 'gerando' AND created_at > now() - interval '30 minutes'`).Scan(&andamento); err != nil {
		return out, false, err
	}
	if andamento > 0 {
		return out, false, apperr.Conflict("Já há um pacote em geração. Aguarde a conclusão.")
	}
	contJSON, _ := json.Marshal(c)
	var criador any
	if p.UserID != uuid.Nil {
		criador = p.UserID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pacotes_contador (id, tenant_id, mes, lojas, todas_lojas, conteudo, origem, como, total, email_para, created_by, ator_nome, status, erro)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		id, mes.Format("2006-01-02"), idsDasLojas(lojas), todas, contJSON, origem, como, cont.TotalXML+cont.TotalEventos, para, criador, p.Nome, status, erro); err != nil {
		return out, false, err
	}
	if err := audit.Log(ctx, tx, "pacote_contador", id, "gerado", map[string]any{"mes": mes.Format("2006-01"), "como": como, "origem": origem}); err != nil {
		return out, false, err
	}
	nomes := map[uuid.UUID]string{}
	for _, l := range lojas {
		nomes[l.ID] = l.Nome
	}
	out, err = lerPacote(tx.QueryRow(ctx, `SELECT `+colunasPacote+` FROM pacotes_contador WHERE id = $1`, id), nomes)
	return out, vazio, err
}

// criar registra o pedido e dispara a montagem. origem: manual ou automatico.
func (s *Service) criar(ctx context.Context, mes time.Time, lojaIDs []uuid.UUID, c Conteudo, origem, como, para, copia string) (Pacote, error) {
	var out Pacote
	var vazio bool
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, vazio, err = s.registrar(ctx, tx, mes, lojaIDs, c, origem, como, para)
		return err
	})
	if err != nil {
		return Pacote{}, err
	}
	s.disparar(ctx, out, vazio, copia, true)
	return out, nil
}

// disparar monta o pacote já registrado (em segundo plano, ou aqui mesmo na rotina do envio automático).
func (s *Service) disparar(ctx context.Context, p Pacote, vazio bool, copia string, emSegundoPlano bool) {
	if vazio {
		return
	}
	if emSegundoPlano {
		bg := context.WithoutCancel(ctx)
		jobs.Go(bg, "pacote do contador: pânico", func() { s.executar(bg, p.ID, copia) }, "id", p.ID)
		return
	}
	s.executar(ctx, p.ID, copia)
}

// executar monta o ZIP, guarda e, se o pedido era por e-mail, envia. Roda em segundo plano (ou direto, na rotina do envio automático).
func (s *Service) executar(ctx context.Context, id uuid.UUID, copia string) {
	defer jobs.Proteger(ctx, "pacote do contador: pânico", func(any) {
		s.falhar(ctx, id, errors.New("erro inesperado ao montar o pacote"))
	}, "id", id)
	if err := s.montarEGuardar(ctx, id); err != nil {
		slog.WarnContext(ctx, "pacote do contador: falhou", "id", id, "erro", err)
		s.falhar(ctx, id, err)
		return
	}
	p, err := s.Obter(ctx, id)
	if err != nil {
		return
	}
	if p.EmailPara != "" {
		if err := s.enviar(ctx, id, p.EmailPara, copia); err != nil {
			slog.WarnContext(ctx, "pacote do contador: envio falhou", "id", id, "erro", err)
		}
		return
	}
	s.avisar(ctx, id, eventos.PacoteContadorPronto, p.MesNome+" · "+p.Lojas, p.NomeArquivo)
}

// falhar registra a falha da geração e avisa no sino.
func (s *Service) falhar(ctx context.Context, id uuid.UUID, causa error) {
	msg := apperrMsg(causa)
	var mesNome string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE pacotes_contador SET status = 'falhou', erro = $2, updated_at = now() WHERE id = $1 RETURNING to_char(mes, 'YYYY-MM')`, id, msg).Scan(&mesNome)
	})
	if err != nil {
		slog.ErrorContext(ctx, "pacote do contador: gravar a falha", "id", id, "erro", err)
		return
	}
	s.avisar(ctx, id, eventos.PacoteContadorFalhou, mesNome, msg)
}

func apperrMsg(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return limitar(ae.Msg, 300)
	}
	return limitar(err.Error(), 300)
}

// limitar apara os espaços e corta com «…» (texto.Reticencias): no máximo n runas. Não é texto.Limitar, que corta seco.
func limitar(s string, n int) string { return texto.Reticencias(strings.TrimSpace(s), n) }

// avisar publica o evento do sino. «pronto» vai só a quem pediu; «falhou» a todos que têm a permissão (a rotina automática não tem «quem pediu»).
func (s *Service) avisar(ctx context.Context, id uuid.UUID, tipo, titulo, detalhe string) {
	p := authctx.Atual(ctx)
	carga := map[string]any{"id": id, "titulo": titulo, "detalhe": detalhe, "automatico": p.Tipo == "sistema"}
	if p.UserID != uuid.Nil {
		carga["user_id"] = p.UserID
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error { return eventos.Publicar(ctx, tx, tipo, id, carga) }); err != nil {
		slog.ErrorContext(ctx, "pacote do contador: publicar o aviso", "id", id, "erro", err)
	}
}

func slug(s string) string {
	s = strings.ToLower(naoSeguro.ReplaceAllString(br.SemAcento(s), "-"))
	return strings.Trim(s, "-")
}

func nomeDoArquivo(mes time.Time, lojas []LojaPacote, todas bool) string {
	suf := "todas-lojas"
	switch {
	case todas:
	case len(lojas) == 1:
		suf = "loja-" + slug(lojas[0].Nome)
	default:
		suf = fmt.Sprintf("%d-lojas", len(lojas))
	}
	return "nitrous-xml-" + mes.Format("2006-01") + "-" + suf + ".zip"
}

// montarEGuardar lê os XML sob RLS, monta o ZIP num arquivo temporário e o guarda, sem juntá-lo na memória.
func (s *Service) montarEGuardar(ctx context.Context, id uuid.UUID) error {
	s.vagas <- struct{}{}
	defer func() { <-s.vagas }()
	var (
		mes     time.Time
		ids     []uuid.UUID
		todas   bool
		contRaw []byte
	)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT mes, lojas, todas_lojas, conteudo FROM pacotes_contador WHERE id = $1`, id).Scan(&mes, &ids, &todas, &contRaw)
	})
	if err != nil {
		return err
	}
	var c Conteudo
	if err := db.DecodificarJSON(contRaw, &c, "pacotes_contador.conteudo"); err != nil {
		return err
	}
	mes = br.InicioMesEm(mes, brt)

	var lojas []LojaPacote
	var empresa string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		// As lojas do pacote já foram conferidas ao pedir; aqui só se leem nome e CNPJ delas.
		rows, err := tx.Query(ctx, `SELECT id, nome, coalesce(cnpj,'') FROM lojas WHERE id = ANY($1) ORDER BY ativo DESC, nome`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l LojaPacote
			if err := rows.Scan(&l.ID, &l.Nome, &l.CNPJ); err != nil {
				return err
			}
			lojas = append(lojas, l)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return tx.QueryRow(ctx, `SELECT nome FROM tenants WHERE id = app_tenant()`).Scan(&empresa)
	})
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp("", "pacote-contador-*.zip")
	if err != nil {
		return err
	}
	defer func() { tmp.Close(); os.Remove(tmp.Name()) }()
	m := novaMontagem(tmp, lojas, func(feitos int) { s.progresso(ctx, id, feitos) })
	run := func(fn func(pgx.Tx) error) error { return s.db.Tx(ctx, fn) }
	if err := m.montar(ctx, run, mes, ids, c); err != nil {
		return err
	}
	if c.ResumoCSV {
		b, err := m.csv()
		if err != nil {
			return err
		}
		if _, err := m.gravar("resumo.csv", b); err != nil {
			return err
		}
	}
	if c.ResumoPDF {
		b, err := resumoPDF(empresa, mes, lojas, m.tot, m.qtdXML, m.qtdEv, s.agora())
		if err != nil {
			return err
		}
		if _, err := m.gravar("resumo.pdf", b); err != nil {
			return err
		}
	}
	if err := m.zip.Close(); err != nil {
		return err
	}
	tamanho := m.lim.n
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	chave := "pacotes-contador/" + authctx.Atual(ctx).TenantID.String() + "/" + id.String() + ".zip"
	if err := s.guardar(ctx, chave, tmp); err != nil {
		return fmt.Errorf("guardar o ZIP: %w", err)
	}
	nome := nomeDoArquivo(mes, lojas, todas)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE pacotes_contador SET status = 'pronto', progresso = $2, qtd_xml = $3, qtd_eventos = $4, bytes = $5, nome_arquivo = $6, arquivo = $7, updated_at = now() WHERE id = $1`,
			id, m.qtdXML+m.qtdEv, m.qtdXML, m.qtdEv, tamanho, nome, chave)
		return err
	})
	if err != nil {
		storage.Remover(ctx, s.st, chave, "fiscal.pacote.descartar_zip")
	}
	return err
}

// guardar grava o ZIP no armazenamento, em fluxo quando ele sabe (o disco sabe), sem copiá-lo para a memória.
func (s *Service) guardar(ctx context.Context, chave string, f *os.File) error {
	if st, ok := s.st.(storage.Streamer); ok {
		return st.PutStream(ctx, chave, f)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	return s.st.Put(ctx, chave, b)
}

// abrir devolve o ZIP guardado para ler em fluxo.
func (s *Service) abrir(ctx context.Context, chave string) (io.ReadCloser, error) {
	if st, ok := s.st.(storage.Streamer); ok {
		return st.Open(ctx, chave)
	}
	b, err := s.st.Get(ctx, chave)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (s *Service) progresso(ctx context.Context, id uuid.UUID, feitos int) {
	//tx:ok o contador de progresso do pacote é só para a barra da tela; a próxima atualização o corrige e o resultado não depende dele
	_ = s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE pacotes_contador SET progresso = $2 WHERE id = $1 AND status = 'gerando'`, id, feitos)
		return err
	})
}

// permVer: ver o histórico vale para quem gera pacotes e para quem só pode ler (a permissão de leitura entra no escopo mcp:read).
const permVer = Permissao + "|" + Permissao + ".ver"

// acesso restringe a leitura aos pacotes cujas lojas a pessoa acessa: quem não vê todas as lojas só vê pacote feito só com as dela.
// Devolve o trecho de SQL (começa com AND); o argumento entra em c, que dá o número do próximo parâmetro.
func acesso(ctx context.Context, tx pgx.Tx, c *db.Condicoes) (string, error) {
	lojas, todas, err := perms.Lojas(ctx, tx)
	if err != nil {
		return "", err
	}
	if todas {
		return "", nil
	}
	return " AND cardinality(lojas) > 0 AND lojas <@ " + c.Param(uuidsOuNil(lojas)) + "::uuid[]", nil
}

// Obter devolve um pacote do histórico (e o progresso, enquanto ele é gerado).
func (s *Service) Obter(ctx context.Context, id uuid.UUID) (Pacote, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return Pacote{}, err
	}
	var out Pacote
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nomes, err := nomesDasLojas(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes().ComArgs(id)
		filtro, err := acesso(ctx, tx, c)
		if err != nil {
			return err
		}
		out, err = lerPacote(tx.QueryRow(ctx, `SELECT `+colunasPacote+` FROM pacotes_contador WHERE id = $1`+filtro, c.Args...), nomes)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pacote")
		}
		return err
	})
	return out, err
}

// Listar devolve o histórico: os pacotes dos últimos 12 meses, do mais novo ao mais antigo. Só lê: o expurgo e a limpeza dos
// pacotes interrompidos são da rotina horária.
func (s *Service) Listar(ctx context.Context) ([]Pacote, error) {
	if err := perms.Require(ctx, permVer); err != nil {
		return nil, err
	}
	out := []Pacote{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nomes, err := nomesDasLojas(ctx, tx)
		if err != nil {
			return err
		}
		c := db.NovasCondicoes()
		filtro, err := acesso(ctx, tx, c)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasPacote+` FROM pacotes_contador WHERE created_at > now() - make_interval(months => 12)`+filtro+` ORDER BY created_at DESC LIMIT 200`, c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := lerPacote(rows, nomes)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// limpar é da rotina horária: dá como falhado o pacote que ficou «gerando» por mais de uma hora (a API reiniciou no meio) e apaga
// do histórico (e do armazenamento) o que passou de 12 meses.
func (s *Service) limpar(ctx context.Context) {
	var chaves []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE pacotes_contador SET status = 'falhou', erro = 'A geração foi interrompida. Gere o pacote novamente.', updated_at = now()
			WHERE status = 'gerando' AND created_at < now() - interval '1 hour'`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `DELETE FROM pacotes_contador WHERE created_at < now() - make_interval(months => $1) RETURNING arquivo`, MesesGuarda)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				return err
			}
			if a != "" {
				chaves = append(chaves, a)
			}
		}
		return rows.Err()
	})
	if err != nil {
		slog.WarnContext(ctx, "pacote do contador: limpeza", "erro", err)
		return
	}
	for _, k := range chaves {
		storage.Remover(ctx, s.st, k, "fiscal.pacote.limpar_vencidos")
	}
}

// ArquivoPacoteFiscal é o ZIP de um pacote pronto, para ler em fluxo (quem recebe fecha o Corpo).
type ArquivoPacoteFiscal struct {
	Nome    string
	Corpo   io.ReadCloser
	Tamanho int64
}

// Baixar devolve o ZIP de um pacote pronto.
func (s *Service) Baixar(ctx context.Context, id uuid.UUID) (ArquivoPacoteFiscal, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return ArquivoPacoteFiscal{}, err
	}
	var nome, chave, status string
	var bytes int64
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes().ComArgs(id)
		filtro, err := acesso(ctx, tx, c)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT nome_arquivo, arquivo, status, bytes FROM pacotes_contador WHERE id = $1`+filtro, c.Args...).Scan(&nome, &chave, &status, &bytes)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Pacote")
		}
		if err != nil {
			return err
		}
		if status == StatusGerando {
			return apperr.Conflict("O pacote ainda está sendo gerado.")
		}
		if status != StatusPronto || chave == "" {
			return apperr.Conflict("O arquivo deste pacote não está mais armazenado. Gere o pacote novamente.")
		}
		if _, err = tx.Exec(ctx, `UPDATE pacotes_contador SET baixado_em = now() WHERE id = $1`, id); err != nil {
			return err
		}
		// o download pelo painel do contador já é registrado por contabilidade (contab_geracao): aqui seria a segunda linha
		if authctx.Atual(ctx).Tipo == "contador" {
			return nil
		}
		return audit.Log(ctx, tx, "pacote_contador", id, "pacote_baixado", nil)
	})
	if err != nil {
		return ArquivoPacoteFiscal{}, err
	}
	r, err := s.abrir(ctx, chave)
	if err != nil {
		return ArquivoPacoteFiscal{}, apperr.Conflict("O arquivo deste pacote não está mais armazenado. Gere o pacote novamente.")
	}
	return ArquivoPacoteFiscal{Nome: nome, Corpo: r, Tamanho: bytes}, nil
}
