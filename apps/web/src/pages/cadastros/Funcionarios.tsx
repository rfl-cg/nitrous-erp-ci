import { msgErro, msgErroSimples, msgCampos, msgFixa, ehSemPermissao } from "../../lib/erro";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { CarregarMais, ContagemLista, TabelaResponsiva } from "../../ui/ListaCartoes";
import { AvisoAtualizar, detalheNaoEncontrado, ErroCarregar, erroDoDetalhe, ErroOpcoes, estadoDaLista, NaoEncontrado } from "../../ui/ErroCarregar";
import { useListaPaginada } from "../../lib/useListaPaginada";
import "./funcionarios.css";
import { AvisoLimite } from "../../shell/AvisoLimite";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, Key, ListChecks, Percent, Plus, Storefront, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type ReactNode } from "react";
import { dataBR, maskCEP, maskCPF, maskPhone, digits } from "../../lib/format";
import { apiNum, numeroAte } from "../../lib/numeros";
import { useParteAuto } from "../../lib/useParteAuto";
import { msgFalhaCEP } from "../../lib/consulta-cep-mapa";
import { RAIZ_ASSISTENTE, useIrParaErro } from "../../lib/ir-para-erro";
import { useSaidaSegura } from "../../lib/saida-segura";
import { useModoUI } from "../../shell/modo-ui";
import { api, useCan, useMe, estadoEmailQuery } from "../../lib/session";
import { CampoProtegido, mascarado, OCULTO, oculto, type Classe } from "../../ui/Protegido";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, useConfirm, useToast } from "../../ui/ui";
import { SenhaInput } from "../../ui/SenhaInput";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { Assistente, useEtapas, type Etapa } from "../../ui/Assistente";
import { Anexos, useAnexos } from "../../ui/Anexos";
import { FotoArquivos } from "../../ui/FotoArquivos";
import { useImagemProtegida, useUrlLocal } from "../../lib/imagem";
import { CamposExtrasInputs } from "../estoque/comum";
import { textoExtra, useCamposExtras } from "./FiltroCampoExtra";
import { ConfirmarPorCodigo } from "../ConfirmarEmail";
import { CadastrosTabs, UFS } from "./comum";
import { Bloco } from "./PessoaEtapas";
import { RegrasVendaBloco } from "./RegrasVenda";
import { GRADE_SEMPRE, GradeHorarios, resumoGradeTexto } from "./GradeHorarios";
import { fmtDiaISO, fmtHora } from "../../lib/datas";
import { useLojas } from "../../lib/listas-apoio";
import { usePrefLocal } from "../../lib/prefs-local";
import { ColunasMenu, alternarNaLista } from "../../ui/ColunasMenu";
import { OQUE } from "../../lib/nomes-apoio";
import { telefoneExibido } from "../../lib/pessoa";
import { useDebouncedValor } from "../../lib/debounce";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { usePerguntaNoCelular } from "../secoesNoCelular";


type ColunaFunc = { id: string; rotulo: string; celula: (f: Schemas["FuncionarioResumo"]) => ReactNode; classe?: string };
const COLUNAS_FUNC: ColunaFunc[] = [
  { id: "codigo", rotulo: "Código", classe: "mono muted", celula: (f) => `#${f.codigo}` },
  { id: "grupo", rotulo: "Grupo", classe: "muted", celula: (f) => f.grupo || "—" },
  { id: "email", rotulo: "E-mail", classe: "muted", celula: (f) => f.email || "—" },
  { id: "telefone", rotulo: "Telefone", classe: "muted num", celula: (f) => telefoneExibido(f) || "—" },
  { id: "celular", rotulo: "Celular", classe: "muted num", celula: (f) => f.celular || "—" },
  { id: "bairro", rotulo: "Bairro", classe: "muted", celula: (f) => f.bairro || "—" },
  { id: "acesso", rotulo: "Acesso", celula: (f) => (f.acesso ? <span className="status s-ok">Liberado</span> : <span className="status s-draft">Bloqueado</span>) },
  { id: "criado_em", rotulo: "Cadastrado em", classe: "muted num", celula: (f) => dataBR(f.criado_em) },
];
const COLUNAS_PADRAO = ["grupo", "email", "telefone", "acesso", "criado_em"];

export function FuncionariosLista() {
  const can = useCan();
  const nav = useNavigate();
  const { data: me } = useMe();
  const [q, setQ] = useState("");
  const dq = useDebouncedValor(q, 250);
  const [bairro, setBairro] = useState("");
  const dbairro = useDebouncedValor(bairro, 250);
  const [acesso, setAcesso] = useState("");
  const [loja, setLoja] = useState("");
  const [grupo, setGrupo] = useState("");
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  // erro-silencioso: só as colunas dos campos extras; sem a definição a lista continua com as colunas padrão
  const extras = useCamposExtras("funcionario").data ?? [];
  const todas: ColunaFunc[] = [...COLUNAS_FUNC, ...extras.map((x): ColunaFunc => ({ id: `x:${x.id}`, rotulo: x.nome, classe: "muted", celula: (f) => textoExtra((f.campos_extras ?? {})[x.id]) }))];
  const [cols, setCols] = usePrefLocal<string[]>("nitrous:colunas:funcionarios", COLUNAS_PADRAO, (v): v is string[] => Array.isArray(v));
  const colunas = todas.filter((c) => cols.includes(c.id));
  const n = colunas.length + 1;
  const lista = useListaPaginada(["funcionarios", "lista", dq, dbairro, acesso, loja, grupo], (page, per_page) => api.call(api.client.GET("/funcionarios", { params: { query: { q: dq || undefined, bairro: dbairro || undefined, acesso: acesso || undefined, loja_id: loja || undefined, grupo_id: grupo || undefined, page, per_page } } })));
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Cadastros</div>
          <h1>Funcionários</h1>
          <ContagemLista lista={lista} />
        </div>
        <div className="actions">
          {can("cadastros.funcionarios.criar") && (
            <Link to="/cadastros/funcionarios/novo" className="btn primary">
              <Plus className="ic" />
              Novo funcionário
            </Link>
          )}
        </div>
      </div>
      <CadastrosTabs />
      <ErroOpcoes q={grupos} oque="os grupos de acesso" />
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar funcionário" placeholder="Nome ou e-mail"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/funcionarios", { params: { query: { q: t, bairro: dbairro || undefined, acesso: acesso || undefined, loja_id: loja || undefined, grupo_id: grupo || undefined, page: 1, per_page: MAX_SUGESTOES } } , signal }))).items ?? [],
            linha: (f) => ({ titulo: f.nome, detalhe: [f.email, f.grupo].filter(Boolean).join(" · ") }),
            abrir: (f) => nav({ to: "/cadastros/funcionarios/$id", params: { id: f.id } }),
          }}
        />
        <select className="mini chip-select" value={acesso} onChange={(e) => setAcesso(e.target.value)} aria-label="Acesso ao sistema">
          <option value="">Acesso: todos</option>
          <option value="sim">Com acesso</option>
          <option value="nao">Sem acesso</option>
        </select>
        {(me?.lojas.length ?? 0) > 1 && (
          <select className="mini chip-select" value={loja} onChange={(e) => setLoja(e.target.value)} aria-label="Loja">
            <option value="">Todas as lojas</option>
            {me!.lojas.map((l) => (
              <option key={l.id} value={l.id}>
                {l.nome}
              </option>
            ))}
          </select>
        )}
        <select className="mini chip-select" value={grupo} onChange={(e) => setGrupo(e.target.value)} aria-label="Grupo de acesso">
          <option value="">Grupo: todos</option>
          {(grupos.data ?? []).map((g) => (
            <option key={g.id} value={g.id}>
              {g.nome}
            </option>
          ))}
        </select>
        <label className="filter-input" style={{ width: 200 }}>
          <input value={bairro} onChange={(e) => setBairro(e.target.value)} placeholder="Bairro" aria-label="Filtrar por bairro" />
        </label>
        <div className="right">
          <ColunasMenu
            colunas={todas.map((c) => ({ id: c.id, rotulo: c.rotulo }))}
            visiveis={cols}
            aoAlternar={(id, marcada) => setCols((x) => alternarNaLista(x, id, marcada))}
            aoRestaurar={() => setCols(COLUNAS_PADRAO)}
            fixas={[{ id: "nome", rotulo: "Nome" }]}
            cabecalho="Colunas visíveis"
            variante="icone"
            title="Colunas"
          />
        </div>
      </div>
      <AvisoAtualizar q={lista} />
      <TabelaResponsiva
        rotulo="Funcionários"
        paginada
        className="table-wrap reveal"
        semCartoes={lista.isLoading || !lista.data?.items.length}
        reiniciar={`${lista.data?.total}`}
        colunas={[{ id: "nome", label: "Nome", prioridade: 1 }, ...colunas.map((c) => ({ id: c.id, label: c.rotulo, prioridade: (COLUNAS_PADRAO.includes(c.id) && c.id !== "grupo" ? 1 : 2) as 1 | 2 }))]}
      >
        <table>
          <thead>
            <tr>
              <th>Nome</th>
              {colunas.map((c) => (
                <th key={c.id}>{c.rotulo}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {lista.isLoading && (
              <tr>
                <td colSpan={n}>
                  <Spinner />
                </td>
              </tr>
            )}
            {estadoDaLista(lista, false) === "erro" && (
              <tr>
                <td colSpan={n}>
                  <ErroCarregar q={lista} oque="os funcionários" />
                </td>
              </tr>
            )}
            {lista.data?.items.length === 0 && (
              <tr>
                <td colSpan={n}>
                  <Empty title="Nenhum funcionário encontrado" />
                </td>
              </tr>
            )}
            {lista.data?.items.map((f, k) => (
              <tr key={f.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => nav({ to: "/cadastros/funcionarios/$id", params: { id: f.id } }), { href: `/cadastros/funcionarios/${f.id}` })}>
                <td className="cell-name">
                  <b><LinkLinha href={`/cadastros/funcionarios/${f.id}`}>{f.nome}</LinkLinha></b>
                  {!f.ativo && <small>Inativo</small>}
                </td>
                {colunas.map((c) => (
                  <td key={c.id} className={c.classe}>{c.celula(f)}</td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
      {/* ContagemLista já diz «200 de N» no título; o aviso do CarregarMais repetiria */}
      {estadoDaLista(lista, !lista.data?.items.length) === "ok" && <CarregarMais lista={lista} avisarCorte={false} />}
    </>
  );
}

type FForm = Schemas["FuncionarioInput"];
const vazio = (loja?: string): FForm => ({
  nome: "",
  ativo: true,
  lojas: loja ? [loja] : [],
  comissao_liberacao: "parcial",
  desconto_max_pct: "100",
  ips: [],
  horario: { entrada: "00:00", inicio_almoco: "12:00", fim_almoco: "12:00", saida: "23:59", dias: [0, 1, 2, 3, 4, 5, 6] },
  grade_horario: GRADE_SEMPRE,
  encerrar_fora_horario: false,
  endereco: {},
  acesso: { permitir: false },
});

export function FuncionarioForm({ id }: { id?: string }) {
  const idsIps = useLinhasComId();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const can = useCan();
  const { data: me } = useMe();
  const { confirm, node } = useConfirm();
  const grupos = useQuery({ queryKey: ["grupos"], queryFn: () => api.call(api.client.GET("/grupos-acesso")) });
  const lojas = useLojas();
  const [f, setF] = useState<FForm>(() => vazio());
  const [base, setBase] = useState<FForm>(() => vazio());
  const alterado = JSON.stringify(f) !== JSON.stringify(base);
  const existente = useQuery({ refetchOnWindowFocus: !alterado, queryKey: ["funcionarios", "item", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/funcionarios/{id}", { params: { path: { id: id! } } })) });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [enviandoEmail, setEnviandoEmail] = useState(false);
  const [confirmandoEmail, setConfirmandoEmail] = useState(false);
  const [pedindoSenha, setPedindoSenha] = useState(false);
  const [senhaAtual, setSenhaAtual] = useState("");
  const fecharSenha = () => {
    setPedindoSenha(false);
    setSenhaAtual("");
  };
  const [foto, setFoto] = useState<File | null>(null);
  const fotoPrevia = useUrlLocal(foto);
  const fotoSalva = useImagemProtegida(existente.data?.foto_id ? `/anexos/${existente.data.foto_id}` : null).url;
  const [pendentes, setPendentes] = useState<File[]>([]);
  const anexos = useAnexos("funcionario", id ?? "");
  // foto e anexos pedem a permissão de editar (a mesma do envio); sem ela os controles não aparecem
  const podeArquivos = can("cadastros.funcionarios.editar");
  // erro-silencioso: o bloco «Campos extras» (CamposExtrasInputs, mesma consulta) mostra a falha com «Tentar de novo»
  const extrasQ = useCamposExtras("funcionario");
  const extras = extrasQ.data ?? [];
  const expiraEmail = existente.data?.email_codigo_expira_em ? Date.parse(existente.data.email_codigo_expira_em) : 0;
  const codigoExpirado = expiraEmail <= Date.now();

  useEffect(() => {
    if (existente.data) {
      const carregado = { ...existente.data, versao: existente.data.atualizado_em, email: mascarado(existente.data.email_pendente) ? existente.data.email : existente.data.email_pendente ?? existente.data.email, codigo_gerente: "", acesso: { ...existente.data.acesso, senha: "" } };
      setBase(carregado);
      setF(carregado);
    }
    else if (!id && me) {
      // a loja padrão entra no começo (f e base): só o que a pessoa mudar depois suja o formulário
      const comLoja = (x: FForm) => (x.lojas.length ? x : { ...x, lojas: [me.loja_atual.id] });
      setF(comLoja);
      setBase(comLoja);
    }
  }, [existente.data, me, id]);

  const set = <K extends keyof FForm>(k: K, v: FForm[K]) => setF((x) => ({ ...x, [k]: v }));
  // CNPJ-62: o CEP se consulta sozinho; ROB-101: CEP não achado ou consulta fora do ar avisa (a pessoa preenche), como no cadastro de pessoa
  const enderecoCEP = useParteAuto(
    { cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", uf: "", ...f.endereco },
    (m) => setF((x) => ({ ...x, endereco: { ...x.endereco, ...m } })),
    { semCodigoMunicipio: true, aoFalharCEP: (e) => !ehSemPermissao(e) && toast(msgFalhaCEP(e), "erro") },
  );
  // PERM-17: o que o servidor mandou oculto ou mascarado num cadastro já gravado
  const prot = id ? existente.data : undefined;
  const protegido = (campo: string, rotulo: string, classe: Classe, valor: string | null | undefined, limpar: () => void, filho: ReactNode, span?: 2) => (
    <CampoProtegido rotulo={rotulo} span={span} alvo={id ? { recurso: "funcionario", id, campo } : undefined} classe={classe} valor={valor} restricoes={prot} aoAlterar={limpar}>
      {filho}
    </CampoProtegido>
  );
  const grade = f.grade_horario || GRADE_SEMPRE;
  const e = (k: string) => erros[k];

  const { completo } = useSearch({ strict: false }) as { completo?: unknown };
  const podeEditar = can(id ? "cadastros.funcionarios.editar" : "cadastros.funcionarios.criar");
  const emEtapas = !id && podeEditar && String(completo ?? "") !== "1";
  // ROB-56: o passo a passo tem o próprio aviso (`sujo` do Assistente); o formulário completo (novo ou edição) usa o gancho de saída segura.
  const comArquivo = !!foto || pendentes.length > 0;
  // no celular o «voltar» do aparelho também não joga fora o que foi digitado no passo a passo (CEL-01)
  const celular = useModoUI() === "celular";
  const pergunta = usePerguntaNoCelular();
  const saida = useSaidaSegura((!emEtapas || celular) && podeEditar && (alterado || comArquivo));
  const etapas: Etapa[] = [
    { id: "dados", titulo: "Dados", texto: "Informe os dados do funcionário. Apenas o nome é obrigatório." },
    { id: "acesso", titulo: "Acesso", texto: "Defina se a pessoa poderá entrar no sistema com e-mail e senha inicial." },
    { id: "grupo", titulo: "Grupo de acesso", texto: "O grupo define o que a pessoa pode ver e fazer no sistema.", visivel: () => f.acesso.permitir },
    { id: "lojas", titulo: "Lojas", texto: "Selecione as lojas em que o funcionário trabalha.", valida: () => f.lojas.length > 0 || "Selecione pelo menos uma loja." },
    { id: "comissao", titulo: "Comissão e horários", texto: "Confira os limites, a comissão e os horários de acesso.", opcional: true, valida: () => !f.acesso.permitir || grade.includes("1") || "Marque ao menos uma hora de acesso ou use «Sempre».", vazia: () => JSON.stringify([f.comissao_pct, f.comissao_liberacao, f.desconto_max_pct, f.codigo_gerente, f.grade_horario, f.encerrar_fora_horario]) === JSON.stringify([undefined, vazio().comissao_liberacao, vazio().desconto_max_pct, undefined, vazio().grade_horario, vazio().encerrar_fora_horario]) },
    { id: "contato", titulo: "Contato e arquivos", texto: "Preencha os telefones, o endereço, os campos extras e envie foto e anexos, se desejar.", opcional: true, vazia: () => !comArquivo && ![f.telefone, f.celular1, f.celular2, ...Object.values(f.endereco ?? {}), ...Object.values(f.campos_extras ?? {})].some(Boolean) },
    { id: "revisao", titulo: "Revisão", texto: "Confira os dados antes de salvar o funcionário." },
  ];
  const et = useEtapas(etapas);
  const mudarModo = (valor: number | undefined) => nav({ to: "/cadastros/funcionarios/novo", search: { completo: valor } as never, replace: true });
  const irParaErro = useIrParaErro(".has-error, .err", emEtapas ? RAIZ_ASSISTENTE : undefined);
  /** Leva ao primeiro campo com erro; no passo a passo, antes à etapa dele (o e-mail mora na etapa de acesso). */
  const mostrarErro = (campos: Record<string, string>) =>
    irParaErro(emEtapas ? (el) => (campos.email && f.acesso.permitir ? et.irPara("acesso") : et.irParaErro(el)) : undefined);

  const enviarFicha = async (senha?: string) => {
    if (f.acesso.permitir && !grade.includes("1")) {
      setErros({ grade_horario: "Marque ao menos uma hora de acesso ou use «Sempre»." });
      mostrarErro({});
      toast("Marque ao menos uma hora de acesso ou use «Sempre».", "erro");
      return;
    }
    // CEL-17A: no celular, mudar o acesso ou um limite pergunta antes e diz o que muda para quem. O código nunca aparece no texto.
    const quem = f.nome.trim() || "Este funcionário";
    const entra = (x: FForm) => x.acesso.permitir && x.ativo !== false;
    const entrava = !!id && entra(base);
    const ipsDe = (x: FForm) => (x.ips ?? []).map((i) => i.trim()).filter(Boolean).sort();
    const doAcesso = (x: FForm) => JSON.stringify([x.acesso.grupo_id || "", [...x.lojas].sort(), x.grade_horario || "", !!x.encerrar_fora_horario, ipsDe(x)]);
    const emailDe = (s?: string) => (s ?? "").trim().toLowerCase();
    // o servidor grava o campo vazio como 100, isto é, sem limite
    const pct = (x: FForm) => Number(apiNum(x.desconto_max_pct) || "100");
    const acesso: string[] = [];
    if (entra(f) && !entrava) acesso.push(`${quem} passa a entrar no sistema, com o grupo e as lojas selecionados.`);
    else if (!entra(f) && entrava) acesso.push(`${quem} deixa de entrar no sistema.`);
    else if (entra(f)) {
      if (doAcesso(f) !== doAcesso(base)) acesso.push(`O grupo, as lojas, os horários de acesso e os IPs permitidos de ${quem} mudam imediatamente.`);
      if (ipsDe(base).length && !ipsDe(f).length) acesso.push(`Sem IPs permitidos, ${quem} passa a ter acesso de qualquer endereço de IP.`);
      // a troca do próprio e-mail já pede a senha atual; a de outra pessoa só vale depois do código enviado ao endereço novo
      if (!existente.data?.proprio && emailDe(f.email) !== emailDe(base.email)) {
        acesso.push(emailDe(f.email) === emailDe(existente.data?.email)
          ? `A alteração de e-mail pendente é cancelada, e o acesso de ${quem} continua com ${f.email?.trim()}.`
          : `O e-mail de acesso de ${quem} passa a ser ${f.email?.trim()} após a confirmação do código enviado a esse endereço.`);
      }
      if (f.acesso.senha) acesso.push(`A senha de acesso de ${quem} é substituída.`);
    }
    const limites: string[] = [];
    if (pct(f) !== pct(id ? base : vazio())) limites.push(pct(f) >= 100 ? `${quem} passa a não ter limite de desconto nas vendas.` : `O desconto máximo de ${quem} passa a ser de ${numeroAte(pct(f), 2)}%.`);
    if (f.codigo_gerente) limites.push(`${quem} passa a ter um novo código de gerente, que libera descontos acima do limite nas vendas.`);
    if (acesso.length || limites.length) {
      const [titulo, botao] = acesso.length ? ["Alterar o acesso deste funcionário?", "Alterar acesso"] : ["Alterar os limites deste funcionário?", "Alterar limites"];
      if (!(await pergunta.perguntar(titulo, [...acesso, ...limites].join(" "), botao))) return;
    }
    setSalvando(true);
    setErros({});
    const body = { ...f } as Record<string, unknown>;
    for (const k of ["id", "codigo", "codigo_gerente_definido", "foto_id", "criado_em", "atualizado_em", "email_pendente", "email_codigo_expira_em", "proprio", "campos_ocultos", "campos_revelaveis"]) delete body[k];
    body.acesso = { permitir: f.acesso.permitir, grupo_id: f.acesso.grupo_id || undefined, senha: f.acesso.senha || undefined };
    if (senha) body.senha_atual = senha;
    if (!f.codigo_gerente) delete body.codigo_gerente;
    if (!f.comissao_pct) delete body.comissao_pct;
    if (!f.sexo) delete body.sexo;
    try {
      const r = id
        ? await api.call(api.client.PUT("/funcionarios/{id}", { params: { path: { id } }, body: body as FForm }))
        : await api.call(api.client.POST("/funcionarios", { body: body as FForm }));
      // o cadastro já está salvo: foto ou anexo que falhar avisa e não desfaz o resto
      if (foto) await api.upload(`/funcionarios/${r.id}/foto`, foto, "foto", "PUT").catch((e) => toast(msgFixa(e, "A foto não foi enviada. Tente novamente na ficha."), "erro"));
      for (const a of pendentes) await api.upload(`/anexos?entidade=funcionario&entidade_id=${r.id}`, a).catch((e) => toast(msgFixa(e, `O anexo ${a.name} não foi enviado.`), "erro"));
      setFoto(null);
      setPendentes([]);
      fecharSenha();
      qc.invalidateQueries({ queryKey: ["funcionarios"] });
      qc.invalidateQueries({ queryKey: ["total"] });
      if (r.email_pendente !== existente.data?.email_pendente) {
        void qc.invalidateQueries({ queryKey: estadoEmailQuery.queryKey });
      }
      toast(id ? "Funcionário atualizado" : "Funcionário cadastrado");
      const salvo = { ...r, versao: r.atualizado_em, email: r.email_pendente ?? r.email, codigo_gerente: "", acesso: { ...r.acesso, senha: "" } };
      if (r.proprio && r.email_pendente && r.email_pendente !== existente.data?.email_pendente) {
        setF(salvo);
        setBase(salvo); // salvou: confirmar o e-mail depois não deixa a ficha «alterada»
        setConfirmandoEmail(true);
      } else if (!id) {
        saida.liberar();
        nav({ to: `/cadastros/funcionarios/${r.id}` });
      } else {
        setF(salvo);
        setBase(salvo); // a ficha salva é o novo começo: seguir na tela não pergunta
      }
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        if (err.fields.senha_atual && senha) return;
        fecharSenha();
        mostrarErro(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
      } else toast("Não foi possível salvar.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  const salvar = () => {
    const atual = existente.data;
    const destino = f.email?.trim().toLowerCase();
    if (atual?.proprio && destino && destino !== atual.email?.toLowerCase() && destino !== atual.email_pendente?.toLowerCase()) {
      setErros({});
      setPedindoSenha(true);
      return;
    }
    return enviarFicha();
  };
  const gerenciarEmail = async (cancelar: boolean) => {
    if (!id) return;
    setEnviandoEmail(true);
    const params = { path: { id } };
    try {
      await api.call(cancelar
        ? api.client.POST("/funcionarios/{id}/email/cancelar", { params })
        : api.client.POST("/funcionarios/{id}/email/reenviar", { params }));
      await Promise.all([existente.refetch(), qc.invalidateQueries({ queryKey: estadoEmailQuery.queryKey })]);
      toast(cancelar ? "Alteração de e-mail cancelada" : "Código reenviado");
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível atualizar a confirmação."), "erro");
    } finally {
      setEnviandoEmail(false);
    }
  };
  const excluir = async () => {
    if (!id || !(await confirm(`Excluir ${f.nome}?`, "O acesso ao sistema também é desativado.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/funcionarios/{id}", { params: { path: { id } } }));
      qc.invalidateQueries({ queryKey: ["funcionarios"] });
      toast("Funcionário excluído");
      saida.liberar();
      nav({ to: "/cadastros/funcionarios" });
    } catch (err) {
      toast(msgErro(err, "Não foi possível excluir."), "erro");
    }
  };

  const formulario = (
    <div className="form-body solo">
      {/* «Foto e anexos» fica fora do fieldset: quem só vê também precisa baixar */}
      <fieldset disabled={!podeEditar} style={{ display: "contents" }}>
        {pedindoSenha && (
          <Modal open title="Confirme sua senha" onClose={fecharSenha}>
            <form className="auth-form" onSubmit={(ev) => { ev.preventDefault(); void enviarFicha(senhaAtual); }}>
              <Field label="Senha atual" error={e("senha_atual")}>
                <SenhaInput autoComplete="current-password" value={senhaAtual} onChange={(ev) => setSenhaAtual(ev.target.value)} required />
              </Field>
              <button className="btn primary" disabled={salvando}>Enviar código</button>
            </form>
          </Modal>
        )}
        {confirmandoEmail && (
          <ConfirmarPorCodigo fechar={() => setConfirmandoEmail(false)} />
        )}
        <section className="fsec reveal" data-etapa="dados acesso grupo">
          <header>
            <h2>Dados gerais</h2>
            <p>Nome, documentos e acesso ao sistema.</p>
          </header>
          <div className="fgrid g4" data-etapa="dados acesso">
            <Field data-etapa="dados" label="Nome" span={2} req error={e("nome")}>
              <Input value={f.nome} onChange={(ev) => set("nome", ev.target.value)} data-testid="func-nome" />
            </Field>
            {protegido("cpf", "CPF", "pessoal", f.cpf, () => set("cpf", ""), (
              <Field data-etapa="dados" label="CPF" error={e("cpf")}>
                <Input kind="inteiro" className="mono" value={maskCPF(f.cpf ?? "")} onChange={(ev) => set("cpf", digits(ev.target.value))} inputMode="numeric" />
              </Field>
            ))}
            {protegido("rg", "RG", "pessoal", f.rg, () => set("rg", ""), (
              <Field data-etapa="dados" label="RG">
                <Input value={f.rg} onChange={(ev) => set("rg", ev.target.value)} />
              </Field>
            ))}
            {protegido("data_nascimento", "Data de nascimento", "pessoal", f.data_nascimento, () => set("data_nascimento", ""), (
              <Field data-etapa="dados" label="Data de nascimento" error={e("data_nascimento")}>
                <Input type="date" value={f.data_nascimento} onChange={(ev) => set("data_nascimento", ev.target.value)} />
              </Field>
            ))}
            <Field data-etapa="dados" label="Sexo">
              <Select value={f.sexo ?? ""} onChange={(ev) => set("sexo", ev.target.value as FForm["sexo"])} placeholder="Selecione" options={[{ value: "F", label: "Feminino" }, { value: "M", label: "Masculino" }, { value: "O", label: "Outro" }]} />
            </Field>
            {protegido("email", "E-mail", "contato", f.email, () => set("email", ""), (
              <Field data-etapa="dados acesso" className="func-email" label="E-mail" req={f.acesso.permitir} error={e("email")} hint={f.acesso.permitir ? "Usado para entrar no sistema." : undefined}>
                <Input kind="email" value={f.email} onChange={(ev) => set("email", ev.target.value)} data-testid="func-email" />
              </Field>
            ))}
            {existente.data?.email_pendente && (
              <div className="func-email-pendente" role="status">
                <strong>{codigoExpirado ? "O código do novo e-mail expirou" : "Aguardando confirmação do novo e-mail"}</strong>
                <span>
                  {codigoExpirado
                    ? <><b>{existente.data.email_pendente}</b> ainda aguarda confirmação.</>
                    : <><b>{existente.data.email_pendente}</b> recebeu um código às {fmtHora(expiraEmail - 15 * 60_000)}, válido até {fmtHora(expiraEmail)}.</>}
                  {" "}Até confirmar, o acesso continua com {existente.data.email}.
                </span>
                <div>
                  <button type="button" className="btn" disabled={enviandoEmail} onClick={() => void gerenciarEmail(false)}>{codigoExpirado ? "Enviar código novo" : "Reenviar código"}</button>
                  <button type="button" className="btn ghost" disabled={enviandoEmail} onClick={() => void gerenciarEmail(true)}>Cancelar alteração</button>
                </div>
              </div>
            )}
            <Field data-etapa="dados" label="Situação">
              <Select value={f.ativo === false ? "false" : "true"} onChange={(ev) => set("ativo", ev.target.value === "true")} options={[{ value: "true", label: "Ativo" }, { value: "false", label: "Inativo" }]} />
            </Field>
          </div>
          <div className="toggle-row" data-etapa="acesso">
            <Key className="ic" />
            <div>
              <b>Permitir acesso ao sistema</b>
              <small>O funcionário entra com o e-mail acima e consome 1 usuário do plano.</small>
            </div>
            <Switch checked={f.acesso.permitir} onChange={(v) => set("acesso", { ...f.acesso, permitir: v })} label="Permitir acesso ao sistema" />
          </div>
          <div data-etapa="acesso"><AvisoLimite recurso="usuarios" /></div>
          {f.acesso.permitir && (
            <div className="fgrid g4" data-etapa="acesso grupo" style={{ marginTop: 14 }}>
              <Field data-etapa="grupo" label="Grupo de acesso" req span={2} error={e("acesso.grupo_id")} hint="Define o que a pessoa pode ver e fazer.">
                <Select value={f.acesso.grupo_id ?? ""} onChange={(ev) => set("acesso", { ...f.acesso, grupo_id: ev.target.value || undefined })} placeholder="Selecione" options={(grupos.data ?? []).map((g) => ({ value: g.id, label: g.nome }))} data-testid="func-grupo" />
                <ErroOpcoes q={grupos} oque="os grupos de acesso" />
              </Field>
              <Field data-etapa="acesso" label={id && existente.data?.acesso.permitir ? "Nova senha" : "Senha inicial"} span={2} error={e("acesso.senha")} hint={id && existente.data?.acesso.permitir ? "Deixe em branco para manter a atual." : "Pelo menos 8 caracteres. A pessoa pode alterar depois."}>
                <SenhaInput autoComplete="new-password" value={f.acesso.senha} onChange={(ev) => set("acesso", { ...f.acesso, senha: ev.target.value })} data-testid="func-senha" />
              </Field>
            </div>
          )}
          <Field data-etapa="dados" label="Observações" className="mt">
            <textarea rows={3} value={f.observacoes ?? ""} onChange={(ev) => set("observacoes", ev.target.value)} />
          </Field>
        </section>

        <section className="fsec reveal" data-etapa="comissao">
          <header>
            <h2>Comissão e descontos</h2>
            <p>Percentual sobre as vendas, quando a comissão fica disponível e quanto de desconto a pessoa pode dar.</p>
          </header>
          <div className="fgrid g4">
            {protegido("comissao_pct", "Comissão", "comissao", f.comissao_pct, () => set("comissao_pct", ""), (
              <Field label="Comissão" error={e("comissao_pct")}>
                <div className="money">
                  <Input className="num" value={f.comissao_pct ?? ""} onChange={(ev) => set("comissao_pct", ev.target.value.replace(/[^\d,.]/g, ""))} placeholder="0" inputMode="decimal" aria-label="Comissão" />
                  <i style={{ borderRadius: "0 var(--radius) var(--radius) 0", borderLeft: 0, borderRight: "1px solid var(--border-strong)" }}>
                    <Percent className="ic sm" />
                  </i>
                </div>
              </Field>
            ))}
            <Field label="Liberação da comissão" span={2}>
              <Select value={f.comissao_liberacao ?? "parcial"} onChange={(ev) => set("comissao_liberacao", ev.target.value as FForm["comissao_liberacao"])} options={[{ value: "parcial", label: "Parcial, conforme o recebimento das parcelas" }, { value: "integral", label: "Integral, assim que for gerado o financeiro" }]} />
            </Field>
            <Field label="Desconto máximo (%)" error={e("desconto_max_pct")}>
              <Input className="num" value={f.desconto_max_pct} onChange={(ev) => set("desconto_max_pct", ev.target.value.replace(/[^\d,.]/g, ""))} inputMode="decimal" />
            </Field>
            <Field label="Código de gerente" span={2} error={e("codigo_gerente")} hint={existente.data?.codigo_gerente_definido ? "Já definido. Digite um novo para alterar." : "Libera descontos acima do limite de outros usuários nas vendas."}>
              <Input type="password" autoComplete="off" value={f.codigo_gerente} onChange={(ev) => set("codigo_gerente", ev.target.value)} placeholder={existente.data?.codigo_gerente_definido ? "••••" : ""} />
            </Field>
          </div>
        </section>

        {id && can("cadastros.funcionarios.ver") && <RegrasVendaBloco id={id} nome={f.nome} podeEditar={podeEditar} />}

        <section className="fsec reveal" data-etapa="comissao" style={emEtapas ? { marginTop: 24 } : undefined}>
          <header>
            <h2>Horários de acesso</h2>
            <p>Fora das horas marcadas, o acesso ao sistema é negado.</p>
          </header>
          {oculto(prot, "funcionario") ? <p className="muted" data-testid="oculto-grade">{OCULTO}</p> : <GradeHorarios value={grade} onChange={(g) => set("grade_horario", g)} encerrar={!!f.encerrar_fora_horario} onEncerrar={(v) => set("encerrar_fora_horario", v)} nome={f.nome || undefined} disabled={!podeEditar} erro={e("grade_horario")} />}
        </section>

        <section className="fsec reveal" data-etapa="acesso">
          <header><h2>Limite os acessos por IP</h2><p>Com IPs vinculados, o funcionário só acessa o sistema a partir deles, inclusive por OAuth, MCP e chaves de API. Sem IPs, o acesso não é limitado.</p></header>
          {oculto(prot, "funcionario") ? <p className="muted" data-testid="oculto-ips">{OCULTO}</p> : <>
            {(f.ips ?? []).map((ip, i) => <div className="funcionario-ip" key={idsIps.chave(i)}>
              <Field label={`IP permitido ${i + 1}`} error={e("ips")}><Input value={ip} onChange={(ev) => set("ips", (f.ips ?? []).map((v, n) => n === i ? ev.target.value : v))} placeholder="192.0.2.10 ou 2001:db8::/32" /></Field>
              <button type="button" className="btn" aria-label={`Remover IP ${i + 1}`} onClick={() => set("ips", idsIps.remover(f.ips ?? [], i))}><Trash className="ic" /></button>
            </div>)}
            {e("ips") && <small className="err">{e("ips")}</small>}
            <button type="button" className="btn" onClick={() => set("ips", [...(f.ips ?? []), ""])} disabled={(f.ips?.length ?? 0) >= 100}><Plus className="ic" />Adicionar IP</button>
          </>}
          <p>Seu IP atual: {me?.ip_atual}. Ao alterar sua própria lista, inclua seu IP atual para manter o acesso.</p>
        </section>

        <section className="fsec reveal" data-etapa="lojas">
          <header>
            <h2>Lojas de acesso</h2>
            <p>Em quais lojas o funcionário trabalha e tem acesso. Selecione pelo menos uma.</p>
          </header>
          {e("lojas") && <small className="err">{e("lojas")}</small>}
          <ErroOpcoes q={lojas} oque={OQUE.lojas} />
          <div className="lojas">
            {(lojas.data ?? []).map((l) => (
              <label key={l.id} className={`loja-card ${f.lojas.includes(l.id) ? "on" : ""}`}>
                <Storefront className="ic" />
                <div>
                  <b>{l.nome}</b>
                  <small>{l.cnpj || "Sem CNPJ"}</small>
                </div>
                <input type="checkbox" checked={f.lojas.includes(l.id)} onChange={(ev) => set("lojas", ev.target.checked ? [...f.lojas, l.id] : f.lojas.filter((x) => x !== l.id))} />
              </label>
            ))}
          </div>
        </section>

        <section className="fsec reveal" data-etapa="contato">
          <header>
            <h2>Contatos e endereço</h2>
            <p>Telefones e endereço residencial.</p>
          </header>
          <div className="fgrid g4">
            {protegido("telefone", "Telefone fixo", "contato", f.telefone, () => set("telefone", ""), (
              <Field label="Telefone fixo">
                <Input kind="telefone" value={f.telefone} onChange={(ev) => set("telefone", maskPhone(ev.target.value))} inputMode="tel" />
              </Field>
            ))}
            {protegido("celular1", "Celular 1", "contato", f.celular1, () => set("celular1", ""), (
              <Field label="Celular 1">
                <Input kind="telefone" value={f.celular1} onChange={(ev) => set("celular1", maskPhone(ev.target.value))} inputMode="tel" />
              </Field>
            ))}
            {protegido("celular2", "Celular 2", "contato", f.celular2, () => set("celular2", ""), (
              <Field label="Celular 2">
                <Input kind="telefone" value={f.celular2} onChange={(ev) => set("celular2", maskPhone(ev.target.value))} inputMode="tel" />
              </Field>
            ))}
            {protegido("endereco.cep", "CEP", "contato", f.endereco?.cep, () => set("endereco", { ...f.endereco, cep: "" }), (
              <Field label="CEP">
                <Input kind="cep" className="mono" value={maskCEP(f.endereco?.cep ?? "")} onChange={(ev) => { set("endereco", { ...f.endereco, cep: ev.target.value }); enderecoCEP.digitarCEP(ev.target.value); }} onBlur={() => { if (!f.endereco?.logradouro) enderecoCEP.digitarCEP(f.endereco?.cep ?? ""); }} inputMode="numeric" />
              </Field>
            ))}
            {protegido("endereco.logradouro", "Logradouro", "contato", f.endereco?.logradouro, () => set("endereco", { ...f.endereco, logradouro: "" }), (
              <Field label="Logradouro" span={2}>
                <Input value={f.endereco?.logradouro} onChange={(ev) => set("endereco", { ...f.endereco, logradouro: ev.target.value })} />
              </Field>
            ), 2)}
            {protegido("endereco.numero", "Número", "contato", f.endereco?.numero, () => set("endereco", { ...f.endereco, numero: "" }), (
              <Field label="Número">
                <Input value={f.endereco?.numero} onChange={(ev) => set("endereco", { ...f.endereco, numero: ev.target.value })} />
              </Field>
            ))}
            {protegido("endereco.complemento", "Complemento", "contato", f.endereco?.complemento, () => set("endereco", { ...f.endereco, complemento: "" }), (
              <Field label="Complemento">
                <Input value={f.endereco?.complemento} onChange={(ev) => set("endereco", { ...f.endereco, complemento: ev.target.value })} />
              </Field>
            ))}
            <Field label="Bairro">
              <Input value={f.endereco?.bairro} onChange={(ev) => set("endereco", { ...f.endereco, bairro: ev.target.value })} />
            </Field>
            <Field label="Cidade">
              <Input value={f.endereco?.cidade} onChange={(ev) => set("endereco", { ...f.endereco, cidade: ev.target.value })} />
            </Field>
            <Field label="UF">
              <Select value={f.endereco?.uf ?? ""} onChange={(ev) => set("endereco", { ...f.endereco, uf: ev.target.value })} placeholder="—" options={UFS.map((u) => ({ value: u, label: u }))} />
            </Field>
          </div>
        </section>

        <section className="fsec reveal" data-etapa="contato" data-testid="func-extras">
          <header>
            <h2>Campos extras</h2>
            <p>
              Campos personalizados da sua empresa. <Link to="/cadastros/auxiliares">Configurar campos</Link>
            </p>
          </header>
          {extrasQ.isSuccess && extras.length === 0 && <p className="muted small">Nenhum campo extra configurado para funcionários.</p>}
          <CamposExtrasInputs entidade="funcionario" valores={(f.campos_extras ?? {}) as Record<string, unknown>} onChange={(v) => set("campos_extras", v)} erros={erros} />
        </section>
      </fieldset>

        {(podeArquivos || id) && (
          <section className="fsec reveal" data-etapa="contato" data-testid="func-arquivos">
            <header>
              <h2>Foto e anexos</h2>
              <p>Foto JPG, PNG ou GIF até 5 MB. Anexos até 10 MB cada.</p>
            </header>
            {podeArquivos && (
              <FotoArquivos
                foto={{ previa: fotoPrevia ?? fotoSalva, rotulo: foto || existente.data?.foto_id ? "Alterar foto" : "Foto", escolher: setFoto }}
                arquivos={id ? undefined : { dica: "Os arquivos são enviados ao salvar.", pendentes, mudar: setPendentes }}
              />
            )}
            {id && (
              <div style={{ marginTop: 12 }}>
                <ErroOpcoes q={anexos} oque={OQUE.anexos} />
                <Anexos entidade="funcionario" id={id} podeEditar={podeArquivos} />
              </div>
            )}
          </section>
        )}
    </div>
  );
  const en = f.endereco ?? {};
  const resumo: Record<string, [string, string | undefined][]> = {
    dados: [
      ["Nome", f.nome], ["CPF", f.cpf && maskCPF(f.cpf)], ["RG", f.rg],
      ["Nascimento", fmtDiaISO(f.data_nascimento)],
      ["Sexo", f.sexo && ({ F: "Feminino", M: "Masculino", O: "Outro" } as Record<string, string>)[f.sexo]], ["E-mail", f.email],
      ["Situação", f.ativo === false ? "Inativo" : "Ativo"], ["Observações", f.observacoes],
    ],
    acesso: [["Acesso ao sistema", f.acesso.permitir ? "Liberado" : "Sem acesso"]],
    grupo: [["Grupo", grupos.data?.find(g => g.id === f.acesso.grupo_id)?.nome]],
    lojas: [["Lojas", lojas.data?.filter(l => f.lojas.includes(l.id)).map(l => l.nome).join(", ")]],
    comissao: [
      ["Comissão", `${f.comissao_pct || "0"}%`],
      ["Liberação", f.comissao_liberacao === "integral" ? "Integral, assim que for gerado o financeiro" : "Parcial, conforme o recebimento das parcelas"],
      ["Desconto máximo", `${f.desconto_max_pct || "100"}%`],
      ["Código de gerente", f.codigo_gerente ? "Definido" : undefined],
      ["Horários de acesso", resumoGradeTexto(grade)],
      ["Encerrar sessões fora do horário", f.encerrar_fora_horario ? "Sim" : undefined],
    ],
    contato: [
      ["Telefone", f.telefone && maskPhone(f.telefone)], ["Celular", f.celular1 && maskPhone(f.celular1)], ["Celular 2", f.celular2 && maskPhone(f.celular2)],
      ["CEP", en.cep && maskCEP(en.cep)],
      ["Endereço", [en.logradouro, en.numero, en.complemento, en.bairro].filter(Boolean).join(", ")],
      ["Cidade", [en.cidade, en.uf].filter(Boolean).join(" / ")],
      ...extras.filter((c) => (f.campos_extras ?? {})[c.id] !== undefined).map((c): [string, string] => [c.nome, textoExtra((f.campos_extras ?? {})[c.id])]),
      ["Foto", foto?.name],
      ["Anexos", pendentes.map((a) => a.name).join(", ") || undefined],
    ],
  };
  if (emEtapas) return (
    <>
    {saida.node}
    {pergunta.node}
    <Assistente
      titulo="Novo funcionário" et={et}
      onCompleto={() => mudarModo(1)}
      sujo={() => comArquivo || JSON.stringify(f) !== JSON.stringify(vazio(me?.loja_atual.id))}
      onFechar={() => { saida.liberar(); void nav({ to: "/cadastros/funcionarios" }); }}
      salvar={salvar} salvando={salvando} rotuloSalvar="Salvar funcionário"
      revisao={{ id: "revisao", conteudo: (
        <div data-testid="revisao">
          {et.visiveis.filter(x => x.id !== "revisao").map(x => (
            <Bloco key={x.id} titulo={x.titulo} etapa={x.id} onEditar={et.irPara} linhas={resumo[x.id] ?? []} />
          ))}
        </div>
      ) }}
    >
      {formulario}
    </Assistente>
    </>
  );
  if (id && existente.isLoading) return <Spinner />;
  // UX-25: a ficha não carregou; sem isto o formulário abria vazio e «Salvar» gravava por cima do cadastro.
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque="o cadastro do funcionário" />;
  // UX-30: 404 (link velho ou cadastro de outra empresa): o formulário abria vazio como cadastro novo e «Salvar» faria PUT num id que não existe.
  if (id && detalheNaoEncontrado(existente)) return <NaoEncontrado titulo="Funcionário não encontrado" text="Ele pode ter sido excluído." voltar="/cadastros/funcionarios" />;
  return (
    <section>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to="/cadastros/funcionarios" className="back">
              <ArrowLeft className="ic sm" /> Funcionários
            </Link>
          </div>
          <h1>{id ? f.nome || "Funcionário" : "Novo funcionário"}</h1>
          {id && existente.data && <div className="sub">Funcionário #{existente.data.codigo}</div>}
        </div>
        {!id && podeEditar && (
          <button className="btn ghost" type="button" onClick={() => mudarModo(undefined)} style={{ marginLeft: "auto" }}>
            <ListChecks className="ic" /> Usar o passo a passo
          </button>
        )}
        <div className="actions">
          {id && can("cadastros.funcionarios.excluir") && (
            <button className="btn ghost" onClick={excluir}>
              <Trash className="ic" />
              Excluir
            </button>
          )}
        </div>
      </div>
      {formulario}
      {podeEditar && (
        <div className="savebar solo">
          <span className="muted">{Object.keys(erros).length ? <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span> : "Ctrl+S salva"}</span>
          <div className="actions">
            <Link to="/cadastros/funcionarios" className="btn ghost">
              Cancelar
            </Link>
            <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="salvar">
              {salvando ? "Salvando…" : "Salvar funcionário"}
            </button>
          </div>
        </div>
      )}
      {node}
      {pergunta.node}
      {saida.node}
    </section>
  );
}
