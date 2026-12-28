package cadastros

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"nitrous/api/internal/platform/acessolog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/seguranca"
)

type Horario struct {
	Entrada      string `json:"entrada" pattern:"^\\d{2}:\\d{2}$" doc:"HH:MM"`
	InicioAlmoco string `json:"inicio_almoco" pattern:"^\\d{2}:\\d{2}$"`
	FimAlmoco    string `json:"fim_almoco" pattern:"^\\d{2}:\\d{2}$"`
	Saida        string `json:"saida" pattern:"^\\d{2}:\\d{2}$"`
	Dias         []int  `json:"dias" maxItems:"500" doc:"Dias permitidos: 0 domingo ... 6 sábado"`
}

type Acesso struct {
	Permitir  bool       `json:"permitir"`
	GrupoID   *uuid.UUID `json:"grupo_id,omitempty" required:"false"`
	GrupoNome string     `json:"grupo_nome,omitempty" required:"false" readOnly:"true"`
	Senha     string     `json:"senha,omitempty" required:"false" writeOnly:"true" doc:"Senha inicial (criação) ou nova senha (vazio mantém)"`
	Convidar  bool       `json:"convidar,omitempty" required:"false" writeOnly:"true" doc:"Só na criação: em vez de senha inicial, envia um convite por e-mail com link de uso único (7 dias) para a pessoa definir a própria senha"`
	// ONB-02: com Convidar, o link vai por este WhatsApp em vez do e-mail (o e-mail continua sendo o login).
	ConvidarWhatsApp string `json:"convidar_whatsapp,omitempty" required:"false" writeOnly:"true" maxLength:"30" sensivel:"contato" doc:"Com convidar: celular com DDD que recebe o link pelo WhatsApp da empresa, em vez do e-mail"`
	ConviteNaoSaiu   bool   `json:"convite_nao_saiu,omitempty" required:"false" readOnly:"true" doc:"Só na resposta da criação: o acesso foi criado, mas o convite não entrou na fila do WhatsApp"`
}

type EnderecoSimples struct {
	CEP         string `json:"cep,omitempty" required:"false" sensivel:"contato"`
	Logradouro  string `json:"logradouro,omitempty" required:"false" maxLength:"120" sensivel:"contato"`
	Numero      string `json:"numero,omitempty" required:"false" maxLength:"20" sensivel:"contato"`
	Complemento string `json:"complemento,omitempty" required:"false" maxLength:"60" sensivel:"contato"`
	Bairro      string `json:"bairro,omitempty" required:"false" maxLength:"120"`
	Cidade      string `json:"cidade,omitempty" required:"false" maxLength:"120"`
	UF          string `json:"uf,omitempty" required:"false"`
}

type FuncionarioInput struct {
	edicao.Precondicao
	SenhaAtual          string          `json:"senha_atual,omitempty" required:"false" writeOnly:"true" doc:"Senha atual para iniciar a troca do próprio e-mail de acesso"`
	IPs                 []string        `json:"ips,omitempty" required:"false" maxItems:"100" doc:"IPs ou faixas CIDR permitidos; vazio libera qualquer IP" sensivel:"funcionario"`
	Nome                string          `json:"nome" maxLength:"150"`
	CPF                 string          `json:"cpf,omitempty" required:"false" sensivel:"pessoal"`
	RG                  string          `json:"rg,omitempty" required:"false" sensivel:"pessoal"`
	DataNascimento      string          `json:"data_nascimento,omitempty" required:"false" sensivel:"pessoal"`
	Sexo                string          `json:"sexo,omitempty" required:"false" enum:"M,F,O,"`
	Email               string          `json:"email,omitempty" required:"false" maxLength:"254" sensivel:"contato"`
	Ativo               *bool           `json:"ativo,omitempty" required:"false"`
	Observacoes         string          `json:"observacoes,omitempty" required:"false" maxLength:"2000"`
	ComissaoPct         *string         `json:"comissao_pct,omitempty" required:"false" sensivel:"comissao"`
	ComissaoLiberacao   string          `json:"comissao_liberacao,omitempty" required:"false" enum:"parcial,integral,"`
	DescontoMaxPct      *string         `json:"desconto_max_pct,omitempty" required:"false"`
	CodigoGerente       string          `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Novo código de gerente (vazio mantém o atual)"`
	RemoverCodigo       bool            `json:"remover_codigo_gerente,omitempty" required:"false"`
	Horario             *Horario        `json:"horario,omitempty" required:"false" doc:"Formato antigo (entrada, almoço, saída e dias). Na leitura é o resumo da grade; na gravação, vale só se grade_horario não vier" sensivel:"funcionario"`
	GradeHorario        string          `json:"grade_horario,omitempty" required:"false" pattern:"^[01]{336}$" doc:"Horários de acesso em grade de meia hora: 336 caracteres 0/1, posição = dia*48 + faixa (dia 0 = domingo; faixa 0 = 00:00 às 00:29). Vazio: não altera a grade" sensivel:"funcionario"`
	EncerrarForaHorario *bool           `json:"encerrar_fora_horario,omitempty" required:"false" doc:"Encerra as sessões da pessoa ao sair do horário de acesso (e avisa 10 minutos antes). Vazio: não altera"`
	Telefone            string          `json:"telefone,omitempty" required:"false" maxLength:"30" sensivel:"contato"`
	Celular1            string          `json:"celular1,omitempty" required:"false" maxLength:"30" sensivel:"contato"`
	Celular2            string          `json:"celular2,omitempty" required:"false" maxLength:"30" sensivel:"contato"`
	Endereco            EnderecoSimples `json:"endereco,omitempty" required:"false"`
	Lojas               []uuid.UUID     `json:"lojas" maxItems:"200" doc:"Lojas em que o funcionário tem acesso"`
	CamposExtras        map[string]any  `json:"campos_extras,omitempty" required:"false" doc:"Campos extras (id do campo → valor). Em campo numérico, número JSON vale o que é; texto é lido em pt-BR: «1.000» é mil e «1,5» um e meio"`
	Acesso              Acesso          `json:"acesso"`

	horarioEnviado *Horario // o formato antigo como chegou (a grade, quando vem, reescreve Horario); só para detectar mudança do formato antigo junto de uma grade ecoada
}

type Funcionario struct {
	EmailCodigoExpiraEm *time.Time `json:"email_codigo_expira_em,omitempty"`
	EmailPendente       string     `json:"email_pendente,omitempty" sensivel:"contato"`
	Proprio             bool       `json:"proprio,omitempty"`
	FuncionarioInput
	ID                    uuid.UUID `json:"id"`
	Codigo                int64     `json:"codigo"`
	CodigoGerenteDefinido bool      `json:"codigo_gerente_definido"`
	FotoID                string    `json:"foto_id,omitempty"`
	CriadoEm              time.Time `json:"criado_em"`
	AtualizadoEm          time.Time `json:"atualizado_em"`
	CamposOcultos         []string  `json:"campos_ocultos,omitempty" required:"false" doc:"PERM-17: classes de campo que não vieram para você"`
	CamposRevelaveis      []string  `json:"campos_revelaveis,omitempty" required:"false" doc:"PERM-17: classes que vieram mascaradas e podem ser mostradas em POST /acesso/revelar"`
}

type FuncionarioResumo struct {
	ID       uuid.UUID `json:"id"`
	Codigo   int64     `json:"codigo"`
	Nome     string    `json:"nome"`
	Email    string    `json:"email" sensivel:"contato"`
	Telefone string    `json:"telefone" sensivel:"contato"`
	Celular  string    `json:"celular" sensivel:"contato"`
	Acesso   bool      `json:"acesso"`
	Ativo    bool      `json:"ativo"`
	CriadoEm time.Time `json:"criado_em"`
	Grupo    string    `json:"grupo" doc:"Nome do grupo de acesso; vazio sem acesso"`
	Bairro   string    `json:"bairro"`
	// CamposExtras: id do campo → valor, para as colunas da lista.
	CamposExtras map[string]any `json:"campos_extras"`
}

var reHora = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
var rePct = regexp.MustCompile(`^\d{1,3}(\.\d{1,2})?$`)

func pct(f apperr.Fields, campo string, v *string) *string {
	if v == nil {
		return nil
	}
	s := num.Normalizar(*v)
	if s == "" {
		return nil
	}
	if !rePct.MatchString(s) {
		f.Add(campo, "Percentual inválido.")
		return nil
	}
	var n float64
	fmt.Sscan(s, &n)
	if n > 100 {
		f.Add(campo, "Use um valor entre 0 e 100.")
	}
	return &s
}

func validarFuncionario(ctx context.Context, tx pgx.Tx, in *FuncionarioInput, id uuid.UUID) error {
	f := apperr.Fields{}
	ok := texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas")
	if in.Horario != nil {
		ok = texto.CabeLista(f, "horario.dias", len(in.Horario.Dias), texto.MaxOpcoes, "A lista de dias") && ok
	}
	if !ok {
		return f.Err()
	}
	if in.IPs != nil {
		clean := []string{}
		for _, r := range in.IPs {
			if strings.TrimSpace(r) != "" {
				clean = append(clean, r)
			}
		}
		in.IPs = clean
	}
	if len(in.IPs) > 100 {
		f.Add("ips", "Use no máximo 100 IPs ou faixas.")
	}
	for i, raw := range in.IPs {
		raw = strings.TrimSpace(raw)
		if a, e := netip.ParseAddr(raw); e == nil && a.Zone() == "" {
			in.IPs[i] = a.Unmap().String()
		} else if p, e := netip.ParsePrefix(raw); e == nil && !p.Addr().Is4In6() {
			in.IPs[i] = p.Masked().String()
		} else {
			f.Add("ips", "Informe IPs IPv4, IPv6 ou faixas CIDR válidos.")
		}
	}

	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	f.SemControle("nome", in.Nome)
	in.CPF = br.Digits(in.CPF)
	if in.CPF != "" && !br.ValidCPF(in.CPF) {
		f.Add("cpf", "CPF inválido.")
	}
	in.Email = texto.NormalizarEmail(in.Email)
	if in.Email != "" && !texto.EmailValido(in.Email) {
		f.Add("email", "E-mail inválido.")
	}
	texto.Cabe(f, "nome", in.Nome, texto.MaxNome, "O nome")
	texto.Cabe(f, "email", in.Email, texto.MaxEmail, "O e-mail")
	texto.Cabe(f, "observacoes", in.Observacoes, texto.MaxObservacoes, "As observações")
	texto.Cabe(f, "telefone", in.Telefone, texto.MaxTelefone, "O telefone")
	texto.Cabe(f, "celular1", in.Celular1, texto.MaxTelefone, "O celular")
	texto.Cabe(f, "celular2", in.Celular2, texto.MaxTelefone, "O celular")
	texto.CabeEndereco(f, "endereco.", in.Endereco.Logradouro, in.Endereco.Numero, in.Endereco.Complemento, in.Endereco.Bairro, in.Endereco.Cidade)
	if in.DataNascimento != "" {
		br.ParseDataMsg(f, "data_nascimento", in.DataNascimento, br.MsgDataFormato)
	}
	in.ComissaoPct = pct(f, "comissao_pct", in.ComissaoPct)
	in.DescontoMaxPct = pct(f, "desconto_max_pct", in.DescontoMaxPct)
	if in.ComissaoLiberacao == "" {
		in.ComissaoLiberacao = "parcial"
	}
	if in.CodigoGerente != "" && len(in.CodigoGerente) < 4 {
		f.Add("codigo_gerente", "Use pelo menos 4 caracteres.")
	}
	if in.GradeHorario != "" {
		if !iam.GradeValida(in.GradeHorario) {
			f.Add("grade_horario", "A grade deve ter 336 posições com 0 ou 1 (7 dias de 48 meias horas).")
		} else {
			// a grade manda; o formato antigo vira o resumo dela
			in.horarioEnviado = in.Horario
			e, ia, fa, sa, dias := iam.GradeLegado(in.GradeHorario)
			in.Horario = &Horario{Entrada: e, InicioAlmoco: ia, FimAlmoco: fa, Saida: sa, Dias: diasLista(dias)}
		}
	}
	if in.Horario == nil {
		in.Horario = &Horario{Entrada: "00:00", InicioAlmoco: "12:00", FimAlmoco: "12:00", Saida: "23:59", Dias: []int{0, 1, 2, 3, 4, 5, 6}}
	}
	h := in.Horario

	for campo, v := range map[string]string{"entrada": h.Entrada, "inicio_almoco": h.InicioAlmoco, "fim_almoco": h.FimAlmoco, "saida": h.Saida} {
		if !reHora.MatchString(v) {
			f.Add("horario."+campo, "Hora inválida (HH:MM).")
		}
	}
	if h.Entrada >= h.Saida {
		f.Add("horario.saida", "A saída deve ser depois da entrada.")
	}
	if h.InicioAlmoco > h.FimAlmoco {
		f.Add("horario.fim_almoco", "O fim do almoço deve ser depois do início.")
	}
	if len(in.Lojas) == 0 {
		f.Add("lojas", "Selecione pelo menos uma loja.")
	}
	in.Endereco.CEP = br.Digits(in.Endereco.CEP)
	in.Endereco.UF = strings.ToUpper(strings.TrimSpace(in.Endereco.UF))
	if in.Acesso.Permitir {
		if in.Email == "" {
			f.Add("email", "O e-mail é obrigatório para quem acessa o sistema.")
		}
		if in.Acesso.GrupoID == nil {
			f.Add("acesso.grupo_id", "Escolha o grupo de acesso.")
		}
	}
	gravados, err := ExtrasGravados(ctx, tx, `SELECT campos_extras FROM funcionarios WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if err := validarExtras(ctx, tx, "funcionario", in.CamposExtras, gravados, f); err != nil {
		return err
	}
	return f.Err()
}

func diasLista(m int16) []int {
	d := []int{}
	for i := 0; i < 7; i++ {
		if m&(1<<i) != 0 {
			d = append(d, i)
		}
	}
	return d
}

func minutosDe(hhmm string) int {
	var h, m int
	fmt.Sscanf(hhmm, "%d:%d", &h, &m)
	return h*60 + m
}

func diasMask(d []int) int16 {
	var m int16
	for _, x := range d {
		if x >= 0 && x <= 6 {
			m |= 1 << x
		}
	}
	return m
}

func (s *Service) ListarFuncionarios(ctx context.Context, f Filtro, lojaID, acesso string) ([]FuncionarioResumo, int, error) {
	if err := perms.Require(ctx, "cadastros.funcionarios.ver"); err != nil {
		return nil, 0, err
	}
	c := db.NovasCondicoes("f.deleted_at IS NULL")
	campos := apperr.Fields{} // filtro ilegível é 422: nunca descartado (a lista voltaria inteira)
	loja, temLoja := db.IDFiltro(campos, "loja_id", lojaID, db.TodasAsLojas)
	db.OpcaoFiltro(campos, "ativo", f.Ativo, "true", "false")
	db.OpcaoFiltro(campos, "acesso", acesso, "sim", "nao")
	termos := busca.Termos(f.Q) // entra dentro da transação (busca sem acento e tolerante a erro de digitação)
	if f.Ativo == "true" || f.Ativo == "false" {
		c.Add("f.ativo = ?", f.Ativo == "true")
	}
	if len(f.IDs) > 0 { // conferência da migração: só estes
		c.Add("f.id = ANY(?)", f.IDs)
	}
	if temLoja {
		c.Add("EXISTS (SELECT 1 FROM funcionario_lojas fl WHERE fl.funcionario_id = f.id AND fl.loja_id = ?)", loja)
	}
	switch acesso {
	case "sim":
		c.Raw("f.user_id IS NOT NULL AND u.ativo")
	case "nao":
		c.Raw("(f.user_id IS NULL OR NOT u.ativo)")
	}
	if f.Bairro != "" {
		c.Add(busca.SemAcento("f.bairro")+" LIKE ?", busca.Contem(busca.Norm(f.Bairro)))
	}
	maps.Copy(campos, c.AddIDs(db.ColID{Col: "u.grupo_id", ID: f.GrupoID}))
	if err := campos.Err(); err != nil {
		return nil, 0, err
	}
	order := map[string]string{"nome": "f.nome", "codigo": "f.codigo", "email": "f.email", "criado_em": "f.created_at"}[f.Sort]
	if order == "" || (f.Sort == "email" && authctx.Atual(ctx).Suporte != nil) { // CD-17: a ordem revelaria o e-mail mascarado
		order = "f.nome"
	}
	dir := db.DirecaoDe(f.Order)
	jan := s.db.Janela(ctx, f.Page, f.PerPage, 0)
	f.Page, f.PerPage = jan.Page, jan.Per
	base := ` FROM funcionarios f LEFT JOIN users u ON u.id = f.user_id LEFT JOIN grupos_acesso g ON g.id = u.grupo_id WHERE `
	var out []FuncionarioResumo
	total := 0
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if temLoja {
			if err := perms.RequireLoja(ctx, tx, loja); err != nil {
				return err
			}
		}
		fuzzy, err := busca.Sonda(ctx, tx, "funcionarios", busca.SemAcento("nome"), termos)
		if err != nil {
			return err
		}
		w := append([]string(nil), c.Onde...)
		if cn, a := busca.Todas(busca.SemAcento("f.nome"), termos, fuzzy, false, c.Args); cn != "" {
			if authctx.Atual(ctx).Suporte != nil { // CD-17: o suporte não busca por e-mail
				c.Args, w = a, append(w, cn)
			} else {
				ce, args := busca.Todas(busca.SemAcento("f.email"), termos, fuzzy, false, a)
				c.Args, w = args, append(w, "("+cn+" OR "+ce+")")
			}
		}
		from := base + strings.Join(w, " AND ")
		if err := tx.QueryRow(ctx, "SELECT count(*)"+from, c.Args...).Scan(&total); err != nil {
			return err
		}
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC; filtros em $n
		rows, err := tx.Query(ctx, `SELECT f.id, f.codigo, f.nome, coalesce(f.email,''), coalesce(f.telefone,''), coalesce(f.celular1,''), coalesce(u.ativo, false), f.ativo, f.created_at, coalesce(g.nome,''), coalesce(f.bairro,''), coalesce(f.campos_extras,'{}'::jsonb)`+
			from+fmt.Sprintf(" ORDER BY %s %s, f.codigo", order, dir)+jan.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FuncionarioResumo])
		return err
	})
	if out == nil {
		out = []FuncionarioResumo{}
	}
	if err == nil {
		acessolog.ListaSensivel(ctx, "cadastros", "funcionarios", len(out), f.Q)
	}
	return out, total, err
}

func obterFuncionario(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Funcionario, error) {
	var x Funcionario
	var dn *time.Time
	var ent, ia, fa, sa time.Time
	var dias int16
	var extras []byte
	var userID *uuid.UUID
	var grupoID *uuid.UUID
	var grupoNome *string
	var userAtivo *bool
	var codHash, foto *string
	var grade string
	var encerrar bool
	err := tx.QueryRow(ctx, `SELECT f.id, f.codigo, f.nome, coalesce(f.cpf,''), coalesce(f.rg,''), f.data_nascimento, coalesce(f.sexo,''), coalesce(f.email,''), f.ativo,
			coalesce(f.observacoes,''), f.comissao_pct::text, f.comissao_liberacao, f.desconto_max_pct::text, f.codigo_gerente_hash,
			f.hora_entrada, f.inicio_almoco, f.fim_almoco, f.hora_saida, f.dias_permitidos,
			coalesce(f.telefone,''), coalesce(f.celular1,''), coalesce(f.celular2,''),
			coalesce(f.cep,''), coalesce(f.logradouro,''), coalesce(f.numero,''), coalesce(f.complemento,''), coalesce(f.bairro,''), coalesce(f.cidade,''), coalesce(f.uf,''),
			f.ips, f.campos_extras, f.foto_key, f.user_id, u.grupo_id, g.nome, u.ativo, coalesce(u.email_pendente,''),
			(SELECT e.expira_em FROM email_codigos e WHERE e.user_id = u.id
				AND e.destino = u.email_pendente AND NOT e.encerrado),
			f.created_at, f.updated_at, f.horario_grade, f.encerrar_fora_horario
		FROM funcionarios f LEFT JOIN users u ON u.id = f.user_id LEFT JOIN grupos_acesso g ON g.id = u.grupo_id
		WHERE f.id = $1 AND f.deleted_at IS NULL`, id).Scan(&x.ID, &x.Codigo, &x.Nome, &x.CPF, &x.RG, &dn, &x.Sexo, &x.Email, &x.Ativo,
		&x.Observacoes, &x.ComissaoPct, &x.ComissaoLiberacao, &x.DescontoMaxPct, &codHash, &ent, &ia, &fa, &sa, &dias,
		&x.Telefone, &x.Celular1, &x.Celular2, &x.Endereco.CEP, &x.Endereco.Logradouro, &x.Endereco.Numero, &x.Endereco.Complemento, &x.Endereco.Bairro,
		&x.Endereco.Cidade, &x.Endereco.UF, &x.IPs, &extras, &foto, &userID, &grupoID, &grupoNome, &userAtivo, &x.EmailPendente, &x.EmailCodigoExpiraEm, &x.CriadoEm, &x.AtualizadoEm, &grade, &encerrar)
	if err == pgx.ErrNoRows {
		return x, apperr.NotFound("Funcionário")
	}
	if err != nil {
		return x, err
	}
	if dn != nil {
		x.DataNascimento = dn.Format("2006-01-02")
	}
	x.CodigoGerenteDefinido = codHash != nil
	if foto != nil {
		x.FotoID = *foto
	}
	h := &Horario{Entrada: ent.Format("15:04"), InicioAlmoco: ia.Format("15:04"), FimAlmoco: fa.Format("15:04"), Saida: sa.Format("15:04"), Dias: []int{}}
	for i := 0; i < 7; i++ {
		if dias&(1<<i) != 0 {
			h.Dias = append(h.Dias, i)
		}
	}
	x.Horario = h
	x.GradeHorario, x.EncerrarForaHorario = grade, &encerrar
	db.DecodificarJSONOuVazio(ctx, extras, &x.CamposExtras, "funcionarios.campos_extras")
	p := authctx.Atual(ctx)
	x.Proprio = userID != nil && *userID == p.UserID
	x.Acesso = Acesso{Permitir: userID != nil && userAtivo != nil && *userAtivo, GrupoID: grupoID}
	if grupoNome != nil {
		x.Acesso.GrupoNome = *grupoNome
	}
	rows, err := tx.Query(ctx, `SELECT loja_id FROM funcionario_lojas WHERE funcionario_id = $1`, id)
	if err != nil {
		return x, err
	}
	x.Lojas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return x, err
}

func (s *Service) ObterFuncionario(ctx context.Context, id uuid.UUID) (Funcionario, error) {
	if err := perms.Require(ctx, "cadastros.funcionarios.ver"); err != nil {
		return Funcionario{}, err
	}
	var x Funcionario
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		x, err = obterFuncionario(ctx, tx, id)
		return err
	})
	if err == nil {
		acessolog.Ver(ctx, "cadastros", "funcionarios", id)
	}
	return x, err
}

func (s *Service) SalvarFuncionario(ctx context.Context, id uuid.UUID, in FuncionarioInput) (Funcionario, error) {
	acao := "criar"
	if id != uuid.Nil {
		acao = "editar"
	}
	if err := perms.Require(ctx, "cadastros.funcionarios."+acao); err != nil {
		return Funcionario{}, err
	}
	pr := authctx.Atual(ctx)
	// PERM-17: o que a pessoa não vê (CPF, contato…) não se apaga nem vira máscara ao salvar
	var atual any
	if id != uuid.Nil && len(pr.Campos) > 0 {
		f, err := s.ObterFuncionario(ctx, id)
		if err != nil {
			return Funcionario{}, err
		}
		atual = f
	}
	if err := acesso.Preservar(ctx, &in, atual); err != nil {
		return Funcionario{}, err
	}
	// os hashes Argon2id saem antes da transação: esperar vaga no semáforo não segura conexão do pool
	convidar := in.Acesso.Convidar && in.Acesso.Permitir
	senhaInicial := in.Acesso.Senha
	if convidar {
		// o convidado define a própria senha pelo link; até lá, a conta tem uma senha que ninguém conhece
		if s.Convites == nil {
			return Funcionario{}, apperr.Conflict("O envio de convites não está disponível neste servidor.")
		}
		senhaInicial = uuid.NewString() + uuid.NewString()
	}
	senha, err := iam.PrepararSenha(ctx, senhaInicial)
	if err != nil {
		return Funcionario{}, err
	}
	var enviarConvite, enviarConfirmacao func()
	var enviarZap func() error
	var hashCodigo string
	if in.CodigoGerente != "" {
		if hashCodigo, err = iam.HashSenha(ctx, in.CodigoGerente); err != nil {
			return Funcionario{}, err
		}
	}
	var out Funcionario
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := validarFuncionario(ctx, tx, &in, id); err != nil {
			return err
		}
		var userID *uuid.UUID
		var versao time.Time
		var antes map[string]any // OE-07: de/para do desconto máximo e da comissão
		if id == uuid.Nil {
			cod, err := numeracao.ProximoCadastro(ctx, tx, numeracao.Funcionario)
			if err != nil {
				return err
			}
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO funcionarios (id, tenant_id, codigo, nome, created_by) VALUES ($1, app_tenant(), $2, $3, $4)`, id, cod, in.Nome, pr.AtorID()); err != nil {
				return err
			}
		} else {
			if antes, err = camposRastreadosFuncionario(ctx, tx, id); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT user_id, updated_at FROM funcionarios WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&userID, &versao); err != nil {
				if err == pgx.ErrNoRows {
					return apperr.NotFound("Funcionário")
				}
				return err
			}
			if err := edicao.Conferir(in.Versao, versao); err != nil {
				return err
			}
			if userID != nil && *userID == pr.UserID && !in.Acesso.Permitir {
				return apperr.Invalid(map[string]string{"acesso.permitir": "Você não pode remover o seu próprio acesso."})
			}
		}
		if in.IPs != nil {
			var anteriores []string
			if err := tx.QueryRow(ctx, `SELECT ips FROM funcionarios WHERE id=$1`, id).Scan(&anteriores); err != nil {
				return err
			}
			if !slices.Equal(anteriores, in.IPs) && !pr.Can("*") {
				return apperr.Forbidden("Só o administrador altera a lista de IPs dos funcionários.")
			}
			if !slices.Equal(anteriores, in.IPs) && userID != nil {
				if err := iam.ExigirPoderSobreUsuario(ctx, tx, *userID); err != nil {
					return err
				}
				if *userID == pr.UserID && !pr.Can("*") {
					return apperr.Forbidden("Só o administrador altera a sua própria lista de IPs.")
				}
				if *userID == pr.UserID && !iam.IPPermitido(in.IPs, authctx.IP(ctx)) {
					return apperr.Invalid(map[string]string{"ips": "Esta regra excluiria seu IP atual. Inclua seu IP antes de salvar para não perder o acesso."})
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE funcionarios SET ips=$2 WHERE id=$1`, id, in.IPs); err != nil {
				return err
			}
			if !slices.Equal(anteriores, in.IPs) {
				if err := alertarRestricao(ctx, tx, id, in.Nome, "a lista de IPs permitidos", len(in.IPs)); err != nil {
					return err
				}
			}
		}
		ativo := in.Ativo == nil || *in.Ativo
		if convidar && !ativo {
			return apperr.Invalid(map[string]string{"acesso.convidar": "convide só funcionário ativo"})
		}
		var dn *string
		if in.DataNascimento != "" {
			dn = &in.DataNascimento
		}
		extras, _ := json.Marshal(num.MapaOuVazio(in.CamposExtras))
		h := in.Horario
		emailContato := in.Email
		var emailLogin, emailPendente string
		if userID != nil {
			if err := tx.QueryRow(ctx, `SELECT email, coalesce(email_pendente, '') FROM users WHERE id = $1 FOR NO KEY UPDATE`, *userID).Scan(&emailLogin, &emailPendente); err != nil {
				return err
			}
			if in.Acesso.Permitir {
				emailContato = emailLogin
			}
		}
		var novaGrade string
		var novoEncerrar bool
		{
			// o horário e os dias valem no login, na renovação, no OAuth e na chave de API: mudá-los é mudar o acesso
			var gradeAtual string
			var encerrarAtual, legadoMudou bool
			var eA, iA, fA, sA string
			var dA int16
			if err := tx.QueryRow(ctx, `SELECT horario_grade, encerrar_fora_horario, to_char(hora_entrada,'HH24:MI'), to_char(inicio_almoco,'HH24:MI'),
				to_char(fim_almoco,'HH24:MI'), to_char(hora_saida,'HH24:MI'), dias_permitidos FROM funcionarios WHERE id = $1`, id).Scan(&gradeAtual, &encerrarAtual, &eA, &iA, &fA, &sA, &dA); err != nil {
				return err
			}
			switch {
			case in.GradeHorario != "":
				novaGrade = in.GradeHorario
				if novaGrade == gradeAtual {
					// grade igual à gravada: o resumo antigo não muda (a grade pode ter vindo de um horário com minutos),
					// a menos que o cliente tenha mudado o formato antigo junto (aí o formato antigo manda, como sempre mandou)
					atual := &Horario{Entrada: eA, InicioAlmoco: iA, FimAlmoco: fA, Saida: sA, Dias: diasLista(dA)}
					if e := in.horarioEnviado; e != nil && (e.Entrada != atual.Entrada || e.InicioAlmoco != atual.InicioAlmoco || e.FimAlmoco != atual.FimAlmoco || e.Saida != atual.Saida || diasMask(e.Dias) != dA) {
						h = e
						novaGrade = iam.GradeDeLegado(minutosDe(h.Entrada), minutosDe(h.InicioAlmoco), minutosDe(h.FimAlmoco), minutosDe(h.Saida), diasMask(h.Dias))
						legadoMudou = true
					} else {
						h = atual
					}
				}
			default:
				if err := tx.QueryRow(ctx, `SELECT hora_entrada IS DISTINCT FROM $2::time OR inicio_almoco IS DISTINCT FROM $3::time OR fim_almoco IS DISTINCT FROM $4::time
					OR hora_saida IS DISTINCT FROM $5::time OR dias_permitidos IS DISTINCT FROM $6::smallint FROM funcionarios WHERE id = $1`,
					id, h.Entrada, h.InicioAlmoco, h.FimAlmoco, h.Saida, diasMask(h.Dias)).Scan(&legadoMudou); err != nil {
					return err
				}
				novaGrade = gradeAtual
				if legadoMudou {
					novaGrade = iam.GradeDeLegado(minutosDe(h.Entrada), minutosDe(h.InicioAlmoco), minutosDe(h.FimAlmoco), minutosDe(h.Saida), diasMask(h.Dias))
				}
			}
			novoEncerrar = encerrarAtual
			if in.EncerrarForaHorario != nil {
				novoEncerrar = *in.EncerrarForaHorario
			}
			mudouHorario := legadoMudou || novaGrade != gradeAtual || novoEncerrar != encerrarAtual
			if userID != nil && *userID == pr.UserID && !strings.Contains(novaGrade, "1") {
				return apperr.Invalid(map[string]string{"grade_horario": "Você não pode zerar o seu próprio horário: ficaria sem acesso ao sistema."})
			}
			if mudouHorario && !pr.Can("*") {
				return apperr.Forbidden("Só o administrador altera o horário de acesso dos funcionários.")
			}
			if mudouHorario && userID != nil {
				if err := iam.ExigirPoderSobreUsuario(ctx, tx, *userID); err != nil {
					return err
				}
				if *userID == pr.UserID && !pr.Can("*") {
					return apperr.Forbidden("Só o administrador altera o seu próprio horário de acesso.")
				}
			}
			if mudouHorario {
				if err := alertarRestricao(ctx, tx, id, in.Nome, "o horário e os dias de acesso", 0); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec(ctx, `UPDATE funcionarios SET nome=$2, cpf=$3, rg=$4, data_nascimento=$5, sexo=$6, email=$7, ativo=$8, observacoes=$9,
			comissao_pct=$10::numeric, comissao_liberacao=$11, desconto_max_pct=coalesce($12::numeric, 100), hora_entrada=$13::time, inicio_almoco=$14::time, fim_almoco=$15::time,
			hora_saida=$16::time, dias_permitidos=$17, telefone=$18, celular1=$19, celular2=$20, cep=$21, logradouro=$22, numero=$23, complemento=$24, bairro=$25,
			cidade=$26, uf=$27, campos_extras=$28, horario_grade=$29, encerrar_fora_horario=$30, updated_at=now() WHERE id=$1`,
			id, in.Nome, num.Nz(in.CPF), num.Nz(in.RG), dn, num.Nz(in.Sexo), num.Nz(emailContato), ativo, num.Nz(in.Observacoes), in.ComissaoPct, in.ComissaoLiberacao, in.DescontoMaxPct,
			h.Entrada, h.InicioAlmoco, h.FimAlmoco, h.Saida, diasMask(h.Dias), num.Nz(in.Telefone), num.Nz(in.Celular1), num.Nz(in.Celular2),
			num.Nz(in.Endereco.CEP), num.Nz(in.Endereco.Logradouro), num.Nz(in.Endereco.Numero), num.Nz(in.Endereco.Complemento), num.Nz(in.Endereco.Bairro), num.Nz(in.Endereco.Cidade), num.Nz(in.Endereco.UF), extras, novaGrade, novoEncerrar)
		if err != nil {
			return err
		}
		if in.CodigoGerente != "" {
			if _, err := tx.Exec(ctx, `UPDATE funcionarios SET codigo_gerente_hash = $2 WHERE id = $1`, id, hashCodigo); err != nil {
				return err
			}
		} else if in.RemoverCodigo {
			if _, err := tx.Exec(ctx, `UPDATE funcionarios SET codigo_gerente_hash = NULL WHERE id = $1`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM funcionario_lojas WHERE funcionario_id = $1`, id); err != nil {
			return err
		}
		for _, l := range in.Lojas {
			if _, err := tx.Exec(ctx, `INSERT INTO funcionario_lojas (tenant_id, funcionario_id, loja_id) VALUES (app_tenant(), $1, $2)`, id, l); err != nil {
				return err
			}
		}
		// Acesso ao sistema: cria/atualiza o usuário; ao tirar o acesso, o usuário é desativado.
		if in.Acesso.Permitir || userID != nil {
			grupo := uuid.Nil
			if in.Acesso.GrupoID != nil {
				grupo = *in.Acesso.GrupoID
			} else if userID != nil {
				if err := tx.QueryRow(ctx, `SELECT grupo_id FROM users WHERE id = $1`, *userID).Scan(&grupo); err != nil {
					return err
				}
			}
			email := in.Email
			if userID != nil {
				email = emailLogin
				if in.Acesso.Permitir && !strings.EqualFold(in.Email, emailLogin) && !strings.EqualFold(in.Email, emailPendente) {
					if pr.UserID != *userID {
						if err := iam.ExigirPoderSobreUsuario(ctx, tx, *userID); err != nil {
							return err
						}
					}
					if s.Confirmacao == nil {
						return apperr.Conflict("O envio de e-mails está indisponível.")
					}
					if enviarConfirmacao, err = s.Confirmacao.PrepararTrocaEmail(ctx, tx, *userID, in.Email, in.SenhaAtual); err != nil {
						return err
					}
				}
				if emailPendente != "" && (!in.Acesso.Permitir || strings.EqualFold(in.Email, emailLogin)) && s.Confirmacao != nil {
					if _, err := s.Confirmacao.GerenciarTrocaFuncionario(ctx, tx, id, true); err != nil {
						return err
					}
				}
			}
			uid, err := iam.SalvarUsuario(ctx, tx, userID, email, in.Nome, senha, grupo, in.Acesso.Permitir && ativo, in.Lojas)
			if err != nil {
				return err
			}
			if userID == nil {
				if _, err := tx.Exec(ctx, `UPDATE funcionarios SET user_id = $2 WHERE id = $1`, id, uid); err != nil {
					return err
				}
				if convidar {
					if numero := strings.TrimSpace(in.Acesso.ConvidarWhatsApp); numero != "" {
						enviarZap, err = s.Convites.PrepararConviteWhatsApp(ctx, tx, uid, in.Nome, in.Email, numero)
					} else {
						enviarConvite, err = s.Convites.PrepararConvite(ctx, tx, uid, in.Nome, in.Email)
					}
					if err != nil {
						return err
					}
				}
			} else if convidar {
				return apperr.Invalid(map[string]string{"acesso.convidar": "Esta pessoa já tem acesso ao sistema."})
			}
		}
		out, err = obterFuncionario(ctx, tx, id)
		if err != nil {
			return err
		}
		det := map[string]any{"nome": in.Nome, "acesso": in.Acesso.Permitir, "ips": out.IPs}
		if antes != nil {
			depois, err := camposRastreadosFuncionario(ctx, tx, id)
			if err != nil {
				return err
			}
			if m := audit.Mudancas("funcionario", antes, depois); len(m) > 0 {
				det["mudancas"] = m
			}
		}
		return audit.Log(ctx, tx, "funcionario", id, map[bool]string{true: "criado", false: "atualizado"}[acao == "criar"], det)
	})
	if err == nil && enviarConvite != nil {
		enviarConvite()
	}
	if err == nil && enviarZap != nil {
		out.Acesso.ConviteNaoSaiu = enviarZap() != nil
	}
	if err == nil && enviarConfirmacao != nil {
		enviarConfirmacao()
	}
	return out, err
}

func (s *Service) GerenciarTrocaEmail(ctx context.Context, id uuid.UUID, cancelar bool) error {
	if err := perms.Require(ctx, "cadastros.funcionarios.editar"); err != nil {
		return err
	}
	if s.Confirmacao == nil {
		return apperr.Conflict("A confirmação de e-mail está indisponível.")
	}
	var enviar func()
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		enviar, err = s.Confirmacao.GerenciarTrocaFuncionario(ctx, tx, id, cancelar)
		return err
	})
	if err == nil {
		enviar()
	}
	return err
}

func (s *Service) ExcluirFuncionario(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "cadastros.funcionarios.excluir"); err != nil {
		return err
	}
	pr := authctx.Atual(ctx)
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var userID *uuid.UUID
		if err := tx.QueryRow(ctx, `UPDATE funcionarios SET deleted_at = now(), ativo = false WHERE id = $1 AND deleted_at IS NULL RETURNING user_id`, id).Scan(&userID); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Funcionário")
			}
			return err
		}
		if userID != nil {
			if *userID == pr.UserID {
				return apperr.Invalid(map[string]string{"id": "Você não pode excluir o seu próprio cadastro."})
			}
			if err := iam.ExigirPoderSobreUsuario(ctx, tx, *userID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET ativo = false WHERE id = $1`, *userID); err != nil {
				return err
			}
			if err := iam.RevogarSessoes(ctx, tx, *userID); err != nil {
				return err
			}
			if err := iam.RevogarMembrosDaPessoa(ctx, tx, *userID); err != nil {
				return err
			}
			if err := iam.RevogarLinksSenha(ctx, tx, *userID); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "funcionario", id, "excluido", nil)
	})
}

func (s *Service) EventosFuncionario(ctx context.Context, id uuid.UUID) ([]audit.Evento, error) {
	if err := perms.Require(ctx, "cadastros.funcionarios.ver"); err != nil {
		return nil, err
	}
	var out []audit.Evento
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := db.ExigirExiste(ctx, tx, "funcionarios", id, "Funcionário"); err != nil {
			return err
		}
		var err error
		out, err = audit.List(ctx, tx, "funcionario", id)
		return err
	})
	out = audit.SemCampos(out, acesso.NomesProtegidos[FuncionarioInput](ctx)) // PERM-17: o histórico não conta o valor de um campo protegido
	return semDestinoDoExtrato(ctx, out), err
}

// camposRastreadosFuncionario lê, como texto, os campos do funcionário que guardam de/para no histórico (audit.rastreados).
func camposRastreadosFuncionario(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var dm, cp, cl string
	err := tx.QueryRow(ctx, `SELECT coalesce(desconto_max_pct::text, ''), coalesce(comissao_pct::text, ''), coalesce(comissao_liberacao, '') FROM funcionarios WHERE id = $1`, id).Scan(&dm, &cp, &cl)
	return map[string]any{"desconto_max_pct": dm, "comissao_pct": cp, "comissao_liberacao": cl}, err
}

// alertarRestricao (S-09) avisa quem administra que a lista de IPs ou o horário de acesso de um funcionário mudou. Só o
// nome da pessoa e o tipo da regra vão no alerta, nunca os endereços.
func alertarRestricao(ctx context.Context, tx pgx.Tx, id uuid.UUID, nome, oque string, n int) error {
	msg := fmt.Sprintf("Foi alterado(a) %s de %s.", oque, nome)
	if n > 0 {
		msg = fmt.Sprintf("Foi alterada %s de %s (agora com %s).", oque, nome, texto.Plural(n, "regra", "regras"))
	}
	_, err := seguranca.Registrar(ctx, tx, seguranca.Alerta{Tipo: seguranca.RestricaoAcessoMudada, Chave: "funcionario:" + id.String() + ":" + oque, IP: authctx.IP(ctx),
		Titulo: "Restrição de acesso alterada: " + nome, Texto: msg, Detalhe: map[string]any{"funcionario": nome, "regra": oque}})
	return err
}
