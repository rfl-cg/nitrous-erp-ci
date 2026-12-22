import { useLinhasComId } from "../../lib/useLinhasComId";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { msgFixa, msgCampos } from "../../lib/erro";
import { ArmazemIndisponivel } from "../../lib/offline/armazem-erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, Buildings, Camera, Globe, ListChecks, LockSimpleOpen, MagnifyingGlass, Paperclip, Plus, Trash, User, Warning, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useSaidaSegura } from "../../lib/saida-segura";
import { RAIZ_ASSISTENTE, useIrParaErro } from "../../lib/ir-para-erro";
import { useRealce } from "../../lib/realce";
import { consultarReceita, mensagemErroCNPJ, tituloNome } from "../../lib/consulta-cnpj";
import { useConsultaCEP } from "../../lib/consulta-cep";
import { capitalizar } from "../../lib/datas";
import { cpfComLetra, cpfDigitado, digits, documentoAoTrocarTipo, limparCNPJ, maskCEP, maskCNPJ, maskCPF, maskPhone, validarCNPJ } from "../../lib/format";
import { enderecoPrincipal } from "../../lib/pessoa";
import { useUrlLocal } from "../../lib/imagem";
import { api, useMe } from "../../lib/session";
import { Assistente, useEtapas } from "../../ui/Assistente";
import { CidadeInput } from "../../ui/CidadeInput";
import { Field, Input, Num, Select, Spinner, Switch, useToast } from "../../ui/ui";
import { CampoProtegido, LinhaProtegida, mascarado, oculto, OCULTO, restrito, type Classe } from "../../ui/Protegido";
import { detalheNaoEncontrado, ErroCarregar, erroDoDetalhe, ErroOpcoes, NaoEncontrado, opcoesFalharam } from "../../ui/ErroCarregar";
import { ErroCondicoes, useCondicoes } from "../financeiro/condicoes";
import { PAPEIS, ROTAS_EM_ETAPAS, UFS, type TipoPessoaRota } from "./comum";
import { DocumentoEscolhido, EtapaDocumento, RevisaoPessoa, etapasPessoa, useDuplicidade } from "./PessoaEtapas";
import { ConsultaCadastroSEFAZ } from "./ConsultaCadastroSEFAZ";
import { EtiquetasCliente } from "../marketing/Etiquetas";
import { Consentimento } from "../marketing/Consentimento";
import { MatrizCampo, RedeAviso } from "./RedeCredito";
import { linkSecao } from "../../lib/secao";
import { useSecaoVisivel } from "../../lib/secao-visivel";
import { useFuncionariosOpcoes } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { radiosTeclado } from "../../ui/useAbasTeclado";

export type Form = Schemas["PessoaEdicao"] & { enderecos: Schemas["Endereco"][]; contatos: Schemas["Contato"][] };

const novoEndereco = (principal = false): Schemas["Endereco"] => ({ principal, cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", uf: "" });
const vazio = (): Form => ({ tipo_pessoa: "PJ", ativo: true, nome: "", enderecos: [novoEndereco(true)], contatos: [], campos_extras: {} });

/** Uso dentro de outra tela (ex.: pedido em campo): só o passo a passo, sem navegar; ao salvar devolve a pessoa e a tela de origem segue de onde parou. */
export type PessoaEmbutida = {
  inicial?: Partial<Form>;
  aoSalvar: (p: Schemas["Pessoa"]) => void;
  aoFechar: () => void;
  /** Sem sinal (Modo vendedor, VC-08): guarda o cadastro no aparelho em vez de chamar a API; devolve a pessoa provisória. Foto e anexos não vão. */
  salvar?: (body: Schemas["PessoaInput"]) => Promise<Schemas["Pessoa"]>;
  /** Texto do aviso depois de salvar (padrão: «Cliente cadastrado»). */
  aviso?: string;
};

export function PessoaForm({ rota, id, embutido }: { rota: TipoPessoaRota; id?: string; embutido?: PessoaEmbutida }) {
  const idsEnderecos = useLinhasComId();
  const idsContatos = useLinhasComId();
  const cfg = PAPEIS[rota];
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { data: me } = useMe();
  const vendedores = useFuncionariosOpcoes();
  const tiposEnd = useQuery({ queryKey: ["tipos-endereco"], queryFn: () => api.call(api.client.GET("/tipos-endereco")) });
  const tiposCont = useQuery({ queryKey: ["tipos-contato"], queryFn: () => api.call(api.client.GET("/tipos-contato")) });
  const condicoes = useCondicoes();
  const extras = useQuery({ queryKey: ["campos-extras", cfg.papel], queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade: cfg.papel } } })) });
  const existente = useQuery({ queryKey: [rota, "item", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id: id! } } })) });

  const [f, setF] = useState<Form>(() => ({ ...vazio(), ...embutido?.inicial }));
  const [formCarregado, setFormCarregado] = useState<Form>();
  const [vendedorEditado, setVendedorEditado] = useState(false);
  const [matrizNome, setMatrizNome] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [buscando, setBuscando] = useState(false);
  const [preenchidos, setPreenchidos] = useRealce<Set<string>>(new Set(), 1000);
  const [pendentes, setPendentes] = useState<File[]>([]);
  const [foto, setFoto] = useState<File | null>(null);
  const fotoPrevia = useUrlLocal(foto);
  const novoRef = useRef(false);
  // Novo cadastro abre em etapas; ?completo=1 (ou editar) mostra o formulário completo. O estado (`f`) é o mesmo nos dois modos.
  const { completo: completoQ } = useSearch({ strict: false }) as { completo?: unknown };
  const emEtapas = !id && ROTAS_EM_ETAPAS.includes(rota) && (!!embutido || String(completoQ ?? "") !== "1");
  const [semDoc, setSemDoc] = useState(false);
  const [alfa, setAlfa] = useState(false);
  const [cnpjAviso, setCnpjAviso] = useState("");
  const cnpjBuscado = useRef("");
  const { duplicado, consultando, conferencia } = useDuplicidade(rota, f.documento, emEtapas);
  const irParaErro = useIrParaErro(".has-error, .crow .invalid", emEtapas ? RAIZ_ASSISTENTE : undefined);
  const et = useEtapas(etapasPessoa({ rota, papel: cfg, f, semDoc, duplicado: !!duplicado, consultando, nExtras: (extras.data ?? []).length, foto, nAnexos: pendentes.length }));

  useEffect(() => {
    if (existente.data) {
      if (formCarregado && (f !== formCarregado || foto || pendentes.length)) return;
      const d = existente.data;
      const carregado: Form = { ...d, versao: d.atualizado_em, enderecos: d.enderecos ?? [], contatos: d.contatos ?? [], campos_extras: d.campos_extras ?? {} };
      setFormCarregado(carregado);
      setF(carregado);
    } else if (!id && me && rota !== "transportadoras" && !f.vendedor_id) {
      setF((x) => ({ ...x, vendedor_id: me.funcionario_id }));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- carrega só quando chegam os dados; o formulário em edição não pode disparar a recarga
  }, [existente.data, me, id]);

  // menu lateral acompanha a seção visível
  const secao = useSecaoVisivel();

  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }));
  // PERM-17: o que o servidor mandou oculto ou mascarado. Só existe num cadastro já gravado.
  const prot = id ? existente.data : undefined;
  const alvo = (campo: string) => (id ? { recurso: cfg.papel, id, campo } : undefined);
  const protegido = (campo: "documento" | "rg" | "data_nascimento" | "email" | "telefone" | "celular" | "fax", rotulo: string, classe: Classe, filho: ReactNode, span?: 2) => (
    <CampoProtegido rotulo={rotulo} span={span} alvo={alvo(campo)} classe={classe} valor={f[campo]} restricoes={prot} aoAlterar={() => set(campo, "")}>
      {filho}
    </CampoProtegido>
  );
  // nas listas o «revelar» vai pela posição no cadastro gravado; a linha nova não tem o que proteger
  const posicao = (lista: { id?: string }[] | null | undefined, linha: { id?: string }) => (linha.id ? (lista ?? []).findIndex((x) => x.id === linha.id) : -1);
  const doEndereco = (i: number, campo: "cep" | "logradouro" | "numero" | "complemento", rotulo: string, filho: ReactNode, span?: 2) => {
    const n = posicao(prot?.enderecos, f.enderecos[i]);
    return (
      <CampoProtegido rotulo={rotulo} span={span} alvo={n < 0 ? undefined : alvo(`enderecos.${n}.${campo}`)} classe="contato" valor={f.enderecos[i][campo]} restricoes={prot} aoAlterar={() => setEnd(i, campo, "")}>
        {filho}
      </CampoProtegido>
    );
  };
  const doContato = (i: number, filho: ReactNode) => {
    const n = posicao(prot?.contatos, f.contatos[i]);
    if (n < 0) return filho;
    if (oculto(prot, "contato")) return <input value="" placeholder={OCULTO} disabled readOnly aria-label="Contato" />;
    if (!mascarado(f.contatos[i].valor)) return filho;
    return <LinhaProtegida rotulo="Contato" alvo={alvo(`contatos.${n}.valor`)!} classe="contato" valor={f.contatos[i].valor} restricoes={prot} aoAlterar={() => setCont(i, "valor", "")} />;
  };
  const err = (k: string) => erros[k];
  const flash = (k: string) => (preenchidos.has(k) ? "filled" : "");

  const buscarCNPJ = async (opts?: { etapas?: boolean }) => {
    const d = limparCNPJ(f.documento);
    if (d.length !== 14) {
      setErros((e) => ({ ...e, documento: "Digite os 14 caracteres do CNPJ." }));
      return;
    }
    setBuscando(true);
    setCnpjAviso("");
    try {
      const r = await consultarReceita(d, { titulo: tituloNome, mascararTelefone: true });
      const end = r.endereco;
      setF((x) => ({
        ...x,
        razao_social: r.razao_social || x.razao_social,
        nome: x.nome || r.fantasia,
        email: x.email || r.email,
        telefone: x.telefone || r.telefone,
        enderecos: [{ ...(x.enderecos[0] ?? novoEndereco(true)), principal: true, ...end }, ...x.enderecos.slice(1)],
      }));
      setPreenchidos(new Set(["razao_social", "nome", "email", "telefone", "end0"]));
      setErros({});
      const alerta = r.alerta;
      // nas etapas o realce dos campos já mostra o preenchimento; só o alerta de situação vira aviso
      if (alerta || !opts?.etapas) toast(alerta ? `CNPJ com situação ${r.situacao}. Confira antes de salvar.` : "Dados do CNPJ preenchidos", alerta ? "erro" : "ok");
    } catch (e) {
      const msg = mensagemErroCNPJ(e);
      if (opts?.etapas) setCnpjAviso(msg);
      else toast(msg, "erro");
    } finally {
      setBuscando(false);
    }
  };

  const consultaCEP = useConsultaCEP();
  const buscarCEP = async (i: number) => {
    const c = digits(f.enderecos[i]?.cep);
    if (c.length !== 8 || f.enderecos[i]?.logradouro) return;
    const { dados: r } = await consultaCEP.buscar(c, `end${i}`); // uma sequência por endereço: o CEP do 2 não derruba a resposta do 1
    // melhor-esforço: CEP não encontrado (ou consulta superada por outra): o usuário preenche
    if (!r) return;
    setF((x) => ({ ...x, enderecos: x.enderecos.map((e, j) => (j === i ? { ...e, logradouro: r.logradouro, bairro: r.bairro, cidade: r.cidade, uf: r.uf, codigo_ibge: r.codigo_ibge, complemento: e.complemento || r.complemento } : e)) }));
    setPreenchidos(new Set(["end" + i]));
  };

  const setEnd = (i: number, k: keyof Schemas["Endereco"], v: unknown) => setF((x) => ({ ...x, enderecos: x.enderecos.map((e, j) => (j === i ? { ...e, [k]: v } : k === "principal" && v ? { ...e, principal: false } : e)) }));
  const setCont = (i: number, k: keyof Schemas["Contato"], v: unknown) => setF((x) => ({ ...x, contatos: x.contatos.map((e, j) => (j === i ? { ...e, [k]: v } : e)) }));

  const salvar = async (eNovo = false) => {
    if (id && !f.versao) return;
    setSalvando(true);
    setErros({});
    const body = { ...f } as Record<string, unknown>;
    for (const k of ["id", "codigo", "papel", "documento_formatado", "situacao", "vendedor_nome", "foto_id", "criado_por", "criado_em", "atualizado_em", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido", "rede", "campos_ocultos", "campos_revelaveis"]) delete body[k];
    // PERM-17: com campo restrito, a linha gravada fica mesmo vazia na tela, e o id vai junto para o servidor manter o que não se vê.
    const manter = (linha: { id?: string }) => !!linha.id && restrito(prot);
    body.enderecos = f.enderecos.filter((e) => e.cep || e.logradouro || e.cidade || manter(e)).map(({ tipo_nome: _t, ...e }) => ({ ...e, tipo_endereco_id: e.tipo_endereco_id || undefined }));
    body.contatos = f.contatos.filter((c) => c.valor || manter(c)).map(({ tipo_nome: _t, ...c }) => ({ ...c, tipo_contato_id: c.tipo_contato_id || undefined }));
    if (!body.vendedor_id) delete body.vendedor_id;
    if (!body.limite_credito) delete body.limite_credito;
    if (rota !== "clientes" || (body.matriz_id ?? "") === (id ? existente.data?.matriz_id ?? "" : "")) delete body.matriz_id; // CRED-02: só manda quando mudou
    if (!body.tipo_contribuinte) delete body.tipo_contribuinte;
    else body.tipo_contribuinte = Number(body.tipo_contribuinte);
    try {
      const salvo = embutido?.salvar
        ? await embutido.salvar(body as Schemas["PessoaInput"])
        : id
        ? await api.call(api.client.PUT(`/${rota}/{id}` as "/clientes/{id}", { params: { path: { id } }, body: body as Schemas["PessoaEdicao"] }))
        : await api.call(api.client.POST(`/${rota}` as "/clientes", { body: body as Schemas["PessoaInput"] }));
      if (foto && !embutido?.salvar) await api.upload(`/${rota}/${salvo.id}/foto`, foto, "foto", "PUT").catch((e) => toast(msgFixa(e, "A foto não foi enviada. Tente de novo na ficha."), "erro"));
      if (!embutido?.salvar) for (const a of pendentes) await api.upload(`/anexos?entidade=${cfg.papel}&entidade_id=${salvo.id}`, a).catch((e) => toast(msgFixa(e, `O anexo ${a.name} não foi enviado.`), "erro"));
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(embutido?.aviso ?? (id ? `${capitalizar(cfg.nome)} atualizad${cfg.artigo}` : `${capitalizar(cfg.nome)} cadastrad${cfg.artigo}`));
      if (embutido) embutido.aoSalvar(salvo);
      else if (eNovo) {
        setF({ ...vazio(), vendedor_id: me?.funcionario_id });
        setVendedorEditado(false);
        setPendentes([]);
        setFoto(null);
        setSemDoc(false);
        setCnpjAviso("");
        cnpjBuscado.current = "";
        if (emEtapas) et.ir(0);
        else window.scrollTo({ top: 0, behavior: "smooth" });
      } else {
        saida.liberar();
        nav({ to: `/cadastros/${rota}/${salvo.id}` });
      }
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        // leva ao primeiro campo com erro; no passo a passo, antes à etapa dele (o documento mora na etapa 1)
        irParaErro(emEtapas ? (el) => (e.fields.documento ? et.irPara("documento") : et.irParaErro(el)) : undefined);
      } else toast(e instanceof ArmazemIndisponivel ? e.message : "Não foi possível salvar agora.", "erro"); // ROB-90: o cadastro sem sinal que o aparelho não guardou
    } finally {
      setSalvando(false);
    }
  };
  novoRef.current = !id;

  useAtalhoSalvar(salvar);


  const tipo = f.tipo_pessoa;
  const secoes = [
    ["s-dados", "Dados gerais"],
    ["s-end", `Endereços`, f.enderecos.length],
    ["s-cont", "Contatos", f.contatos.length],
    ...(rota === "clientes" ? [["s-cred", "Crédito"]] : []),
    ...(rota !== "transportadoras" ? [["s-extra", "Campos extras"]] : []),
    ...(rota !== "transportadoras" ? [["s-anexos", rota === "clientes" ? "Foto e anexos" : "Anexos"]] : []),
    ["s-obs", "Observações"],
  ] as [string, string, number?][];

  const de = (id: string) => (emEtapas ? { "data-etapa": id } : {});
  const alterarTipo = (tipo_pessoa: Form["tipo_pessoa"]) =>
    setF((x) => ({ ...x, tipo_pessoa, documento: documentoAoTrocarTipo(x.documento, x.tipo_pessoa, tipo_pessoa), orgao_publico: x.orgao_publico && tipo_pessoa === "PJ" }));
  const setDocumento = (d: string) => {
    setSemDoc(false);
    setCnpjAviso("");
    setErros(({ documento: _d, ...r }) => r);
    setF((x) => {
      const tipo_pessoa = d ? (/^\d{1,11}$/.test(d) ? "PF" : "PJ") : x.tipo_pessoa;
      return { ...x, documento: d, tipo_pessoa, orgao_publico: x.orgao_publico && tipo_pessoa === "PJ" };
    });
  };
  // O vendedor padrão chega com o `me` e é preenchido num efeito, depois do primeiro render: fica fora da comparação,
  // e só outra escolha de vendedor suja o cadastro.
  const base = JSON.stringify({ ...vazio(), vendedor_id: undefined });
  const vendedorAlterado = vendedorEditado && f.vendedor_id !== me?.funcionario_id;
  // ROB-21: o assistente tem o próprio aviso (`sujo` abaixo); o formulário completo (novo ou edição) usa o gancho de saída segura.
  const sujoNovo = () => JSON.stringify({ ...f, vendedor_id: undefined }) !== base || vendedorAlterado || !!foto || pendentes.length > 0 || semDoc;
  const sujoForm = id ? !!formCarregado && (JSON.stringify(f) !== JSON.stringify(formCarregado) || !!foto || pendentes.length > 0) : sujoNovo();
  const saida = useSaidaSegura(!embutido && !emEtapas && sujoForm);
  // O carregamento volta cedo só depois de todos os ganchos (regra dos ganchos: a mesma ordem em todo render).
  if (id && existente.isLoading) return <Spinner />;
  // sem isto a falha abria o formulário vazio, como se fosse um cadastro novo, e salvar apagaria os dados (TD-ERRO-LISTAS-e)
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque={`o cadastro ${cfg.artigo === "a" ? "da" : "do"} ${cfg.nome}`} />;
  // UX-30: 404 (link velho ou cadastro de outra empresa): o formulário abria vazio como cadastro novo e «Salvar» faria PUT num id que não existe.
  if (id && detalheNaoEncontrado(existente))
    return <NaoEncontrado titulo={`${capitalizar(cfg.nome)} não encontrad${cfg.artigo}`} text="Ele pode ter sido excluído." voltar={`/cadastros/${rota}`} />;
  const irCompleto = () => nav({ to: `/cadastros/${rota}/novo` as never, search: { completo: 1 } as never, replace: true });
  const voltarEtapas = () => {
    // estrangeiro e cadastro já preenchido sem documento seguem para Dados (o passo 1 exigiria um documento válido)
    if (f.tipo_pessoa === "EX" || (!limparCNPJ(f.documento) && (f.nome || f.razao_social))) {
      setSemDoc(true);
      et.irPara("dados");
    } else et.ir(0);
    nav({ to: `/cadastros/${rota}/novo` as never, search: {} as never, replace: true });
  };

  const ufConsulta = enderecoPrincipal(f.enderecos)?.uf ?? "";
  const campoIE = (
    <Field como="div" label="Inscrição estadual" error={err("ie")}>
      <div className="inchk">
        <Input className="mono" aria-label="Inscrição estadual" value={f.ie_isento ? "" : f.ie} disabled={!!f.ie_isento} onChange={(e) => set("ie", e.target.value)} placeholder={f.ie_isento ? "Isento" : ""} />
        <label className="ck">
          <input type="checkbox" checked={!!f.ie_isento} onChange={(e) => set("ie_isento", e.target.checked)} /> Isento
        </label>
      </div>
    </Field>
  );
  const corpo = (
    <>
    <section className="fsec reveal" id="s-dados" {...de("dados contato")}>
      <header>
        <h2>Dados gerais</h2>
        <p>Tipo de pessoa, documentos e contato principal.</p>
      </header>
      {!emEtapas && (
      <div className="type-pick" role="radiogroup" aria-label={`Tipo de ${cfg.nome}`} {...radiosTeclado(true)}>
        {(
          [
            ["PF", "Pessoa física", "CPF", User],
            ["PJ", "Pessoa jurídica", "CNPJ", Buildings],
            ["EX", "Estrangeiro", "Documento estrangeiro", Globe],
          ] as const
        ).map(([v, l, s, Ic]) => (
          <button key={v} type="button" role="radio" aria-checked={tipo === v} onClick={() => alterarTipo(v)}>
            <Ic className="ic" />
            <b>{l}</b>
            <small>{s}</small>
          </button>
        ))}
      </div>
      )}

      {tipo === "PJ" && (
        <div className="fgrid g4" key="pj" {...de("dados")}>
          {!emEtapas && (
          protegido("documento", "CNPJ", "pessoal", (
            <Field como="div" label="CNPJ" span={2} error={err("documento")} hint="Clique em Buscar dados para preencher razão social e endereço.">
              <div className="inbtn">
                <Input kind="cpfcnpj" className="mono" aria-label="CNPJ" value={maskCNPJ(f.documento ?? "")} onChange={(e) => set("documento", limparCNPJ(e.target.value))} placeholder="00.000.000/0000-00" data-testid="documento" />
                <button className="btn" type="button" onClick={() => buscarCNPJ()} disabled={buscando} data-testid="buscar-cnpj">
                  {buscando ? <Spinner /> : <MagnifyingGlass className="ic" />}
                  {buscando ? "Buscando…" : "Buscar dados"}
                </button>
              </div>
            </Field>
          ), 2)
          )}
          {situacaoVendedor()}
          <Field label="Razão social" span={2} error={err("razao_social")} className={flash("razao_social")}>
            <Input value={f.razao_social} onChange={(e) => set("razao_social", e.target.value)} />
          </Field>
          <Field label="Nome fantasia" span={2} req error={err("nome")} className={flash("nome")}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="nome" />
          </Field>
          {rota === "clientes" && !embutido?.salvar ? (
            <div className="consulta-cadastro-sefaz-campo">
              {campoIE}
              <ConsultaCadastroSEFAZ
                key={JSON.stringify([id, ufConsulta, f.documento, f.ie, f.ie_isento, f.tipo_contribuinte])}
                uf={ufConsulta}
                cnpj={f.documento ?? ""}
                ie={f.ie_isento ? "" : f.ie ?? ""}
                aplicar={(s) => setF((x) => ({
                  ...x, ie: s.ie || (s.indicador_ie === 9 ? "" : x.ie), ie_isento: s.indicador_ie === 2, tipo_contribuinte: s.indicador_ie,
                }))}
              />
            </div>
          ) : campoIE}
          {rota === "clientes" && f.tipo_pessoa === "PJ" && (
            <div className="f s2">
              <div className="toggle-row">
                <b>Entidade da administração pública</b>
                <Switch checked={!!f.orgao_publico} onChange={(v) => set("orgao_publico", v)} label="Entidade da administração pública" />
              </div>
            </div>
          )}
          {rota !== "transportadoras" && (
            <Field label="Tipo de contribuinte">
              <Select value={String(f.tipo_contribuinte ?? "")} onChange={(e) => set("tipo_contribuinte", (e.target.value ? Number(e.target.value) : undefined) as never)} placeholder="Selecione" options={[{ value: "1", label: "Contribuinte ICMS" }, { value: "2", label: "Contribuinte isento" }, { value: "9", label: "Não contribuinte" }]} />
            </Field>
          )}
          <Field label="Inscrição municipal">
            <Input value={f.im} onChange={(e) => set("im", e.target.value)} />
          </Field>
          {rota !== "transportadoras" && (
            <Field label="Inscrição SUFRAMA">
              <Input value={f.suframa} onChange={(e) => set("suframa", e.target.value)} />
            </Field>
          )}
          <Field label="Responsável">
            <Input value={f.responsavel} onChange={(e) => set("responsavel", e.target.value)} placeholder="Pessoa de contato na empresa" />
          </Field>
        </div>
      )}
      {tipo === "PF" && (
        <div className="fgrid g4" key="pf" {...de("dados")}>
          <Field label="Nome completo" span={2} req error={err("nome")}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="nome" />
          </Field>
          {!emEtapas && (
          protegido("documento", "CPF", "pessoal", (
            <Field label="CPF" error={err("documento")}>
              <Input kind="cpfcnpj" className="mono" value={cpfComLetra(f.documento) ? f.documento : maskCPF(f.documento ?? "")} onChange={(e) => set("documento", cpfDigitado(e.target.value))} placeholder="000.000.000-00" inputMode="numeric" data-testid="documento" />
            </Field>
          ))
          )}
          {protegido("rg", "RG", "pessoal", (
            <Field label="RG">
              <Input value={f.rg} onChange={(e) => set("rg", e.target.value)} />
            </Field>
          ))}
          {protegido("data_nascimento", "Data de nascimento", "pessoal", (
            <Field label="Data de nascimento" error={err("data_nascimento")}>
              <Input type="date" value={f.data_nascimento} onChange={(e) => set("data_nascimento", e.target.value)} />
            </Field>
          ))}
          {situacaoVendedor()}
        </div>
      )}
      {tipo === "EX" && (
        <div className="fgrid g4" key="ex" {...de("dados")}>
          <Field label="Nome" span={2} req error={err("nome")}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="nome" />
          </Field>
          {protegido("documento", "Documento estrangeiro", "pessoal", (
            <Field label="Documento estrangeiro" error={err("documento")}>
              <Input value={f.documento} onChange={(e) => set("documento", e.target.value)} />
            </Field>
          ))}
          <Field label="País">
            <Input value={f.pais} onChange={(e) => set("pais", e.target.value)} placeholder="Estados Unidos" />
          </Field>
          {situacaoVendedor()}
        </div>
      )}
      <div className="divider" {...de("contato")} />
      <div className="fgrid g4" {...de("contato")}>
        {protegido("email", "E-mail", "contato", (
          <Field label="E-mail" error={err("email")} className={flash("email")}>
            <Input kind="email" value={f.email} onChange={(e) => set("email", e.target.value)} placeholder="nome@empresa.com.br" />
          </Field>
        ))}
        {protegido("telefone", rota === "clientes" ? "Telefone comercial" : "Telefone", "contato", (
          <Field label={rota === "clientes" ? "Telefone comercial" : "Telefone"} className={flash("telefone")}>
            <Input kind="telefone" value={f.telefone} onChange={(e) => set("telefone", maskPhone(e.target.value))} placeholder="(00) 0000-0000" inputMode="tel" />
          </Field>
        ))}
        {protegido("celular", "Celular", "contato", (
          <Field label="Celular">
            <Input kind="telefone" value={f.celular} onChange={(e) => set("celular", maskPhone(e.target.value))} placeholder="(00) 00000-0000" inputMode="tel" />
          </Field>
        ))}
        {rota === "clientes" && (
          <>
            <Field label="Site">
              <Input value={f.site} onChange={(e) => set("site", e.target.value)} placeholder="www.empresa.com.br" />
            </Field>
            {protegido("fax", "FAX", "contato", (
              <Field label="FAX">
                <Input value={f.fax} onChange={(e) => set("fax", maskPhone(e.target.value))} />
              </Field>
            ))}
          </>
        )}
      </div>
      {rota === "clientes" && <Consentimento id={id} emailAlterado={!!id && (f.email ?? "").trim().toLowerCase() !== (existente.data?.email ?? "").trim().toLowerCase()} />}
      {rota === "clientes" && id && <EtiquetasCliente id={id} />}
    </section>

    <section className="fsec reveal" id="s-end" {...de("endereco")}>
      <header>
        <h2>Endereços</h2>
        <p>Cadastre quantos precisar. O principal é usado nas notas fiscais. O CEP preenche o resto.</p>
        <button className="btn ghost hbtn" type="button" onClick={() => set("enderecos", [...f.enderecos, novoEndereco(f.enderecos.length === 0)])}>
          <Plus className="ic" />
          Adicionar endereço
        </button>
      </header>
      {f.enderecos.length > 0 && <ErroOpcoes q={tiposEnd} oque="os tipos de endereço" />}
      {f.enderecos.length === 0 && <p className="muted small">Nenhum endereço.</p>}
      {f.enderecos.map((e, i) => (
        <div className={`rep ${flash("end" + i)}`} key={idsEnderecos.chave(i)}>
          <div className="rep-head">
            <select className="mini" value={e.tipo_endereco_id ?? ""} onChange={(ev) => setEnd(i, "tipo_endereco_id", ev.target.value || undefined)} aria-label="Tipo de endereço">
              <option value="">Tipo</option>
              {(tiposEnd.data ?? []).map((t) => (
                <option key={t.id} value={t.id}>
                  {t.nome}
                </option>
              ))}
            </select>
            <label className="ck">
              <input type="radio" name="principal" checked={!!e.principal} onChange={() => setEnd(i, "principal", true)} /> Principal
            </label>
            <button className="icon-btn rm" type="button" aria-label="Remover endereço" onClick={() => set("enderecos", idsEnderecos.remover(f.enderecos, i))}>
              <Trash className="ic" />
            </button>
          </div>
          <div className="fgrid g4">
            {doEndereco(i, "cep", "CEP", (
              <Field label="CEP" error={err(`enderecos[${i}].cep`)}>
                <Input kind="cep" className="mono" value={maskCEP(e.cep ?? "")} onChange={(ev) => setEnd(i, "cep", ev.target.value)} onBlur={() => buscarCEP(i)} placeholder="00000-000" inputMode="numeric" />
              </Field>
            ))}
            {doEndereco(i, "logradouro", "Logradouro", (
              <Field label="Logradouro" span={2}>
                <Input value={e.logradouro} onChange={(ev) => setEnd(i, "logradouro", ev.target.value)} />
              </Field>
            ), 2)}
            {doEndereco(i, "numero", "Número", (
              <Field label="Número">
                <Input value={e.numero} onChange={(ev) => setEnd(i, "numero", ev.target.value)} />
              </Field>
            ))}
            {doEndereco(i, "complemento", "Complemento", (
              <Field label="Complemento">
                <Input value={e.complemento} onChange={(ev) => setEnd(i, "complemento", ev.target.value)} />
              </Field>
            ))}
            <Field label="Bairro">
              <Input value={e.bairro} onChange={(ev) => setEnd(i, "bairro", ev.target.value)} />
            </Field>
            <Field label="Cidade">
              <CidadeInput
                value={e.cidade ?? ""}
                uf={e.uf ?? ""}
                aria-label="Cidade"
                aoTexto={(v) => setF((x) => ({ ...x, enderecos: x.enderecos.map((en, j) => (j === i ? { ...en, cidade: v, codigo_ibge: "" } : en)) }))}
                aoEscolher={(m) => setF((x) => ({ ...x, enderecos: x.enderecos.map((en, j) => (j === i ? { ...en, cidade: m.nome, uf: m.uf, codigo_ibge: m.codigo } : en)) }))}
              />
            </Field>
            <Field label="UF" error={err(`enderecos[${i}].uf`)}>
              <Select value={e.uf ?? ""} onChange={(ev) => setF((x) => ({ ...x, enderecos: x.enderecos.map((en, j) => (j === i ? { ...en, uf: ev.target.value, codigo_ibge: "" } : en)) }))} placeholder="—" options={UFS.map((u) => ({ value: u, label: u }))} />
            </Field>
          </div>
        </div>
      ))}
    </section>

    <section className="fsec reveal" id="s-cont" {...de("contato")}>
      <header>
        <h2>Contatos</h2>
        <p>Pessoas e canais extras (WhatsApp, e-mail do financeiro…).</p>
        <button className="btn ghost hbtn" type="button" onClick={() => set("contatos", [...f.contatos, { valor: "", nome: "", tipo_contato_id: tiposCont.data?.[0]?.id }])}>
          <Plus className="ic" />
          Adicionar contato
        </button>
      </header>
      {f.contatos.length > 0 && <ErroOpcoes q={tiposCont} oque="os tipos de contato" />}
      {f.contatos.length === 0 && <p className="muted small">Nenhum contato extra.</p>}
      {f.contatos.map((c, i) => (
        <div className="crow" key={idsContatos.chave(i)}>
          <select className="mini" value={c.tipo_contato_id ?? ""} onChange={(e) => setCont(i, "tipo_contato_id", e.target.value || undefined)} aria-label="Tipo de contato">
            <option value="">Tipo</option>
            {(tiposCont.data ?? []).map((t) => (
              <option key={t.id} value={t.id}>
                {t.nome}
              </option>
            ))}
          </select>
          <input value={c.nome ?? ""} onChange={(e) => setCont(i, "nome", e.target.value)} placeholder="Nome (ex.: Marcos – compras)" aria-label="Nome do contato" />
          {doContato(i, (
            <input value={c.valor ?? ""} onChange={(e) => setCont(i, "valor", e.target.value)} placeholder="Contato" aria-label="Contato" className={err(`contatos[${i}].valor`) ? "invalid" : ""} />
          ))}
          <button className="icon-btn rm" type="button" aria-label="Remover contato" onClick={() => set("contatos", idsContatos.remover(f.contatos, i))}>
            <Trash className="ic" />
          </button>
        </div>
      ))}
    </section>

    {rota === "clientes" && (
      <section className="fsec reveal" id="s-cred" {...de("credito")}>
        <header>
          <h2>Limite de crédito</h2>
          <p>Deixe em branco para não limitar.</p>
        </header>
        <div className="fgrid g4">
          <CampoProtegido rotulo="Limite" alvo={alvo("limite_credito")} classe="credito" valor={f.limite_credito} restricoes={prot} aoAlterar={() => set("limite_credito", "")}>
            <Field label="Limite" error={err("limite_credito")}>
              <div className="money">
                <i>R$</i>
                <Input className="num" value={f.limite_credito ?? ""} onChange={(e) => set("limite_credito", e.target.value.replace(/[^\d,.]/g, ""))} placeholder="0,00" inputMode="decimal" aria-label="Limite de crédito" />
              </div>
            </Field>
          </CampoProtegido>
          {((condicoes.data?.length ?? 0) > 0 || opcoesFalharam(condicoes)) && (
            <Field label={rota === "clientes" ? "Condição de pagamento padrão (venda)" : "Condição de pagamento padrão (compra)"} span={2} hint="Preenche as vendas e compras novas; dá para trocar no documento.">
            {condicoes.data && (
              <Select
                value={f.condicao_pagamento_id ?? ""}
                onChange={(e) => set("condicao_pagamento_id", e.target.value)}
                placeholder="Nenhuma"
                options={(condicoes.data ?? []).filter((c) => c.ativa || c.id === f.condicao_pagamento_id).map((c) => ({ value: c.id, label: c.nome }))}
                aria-label="Condição de pagamento padrão"
                data-testid="condicao-padrao"
              />
            )}
            <ErroCondicoes />
          </Field>
          )}
          {rota === "clientes" && <Field como="grupo" label="Matriz (limite compartilhado)" span={2} error={err("matriz_id")} hint="Para filiais de uma rede: a matriz e as filiais dividem o mesmo limite de crédito.">
            <MatrizCampo valor={f.matriz_id ?? undefined} nome={matrizNome || existente.data?.rede?.matriz_nome} proprioId={id} onChange={(mid, nome) => { setMatrizNome(nome); set("matriz_id", mid); }} />
            {!!id && !!existente.data?.rede && f.matriz_id === (existente.data.matriz_id ?? "") && <RedeAviso rede={existente.data.rede} />}
          </Field>}
        </div>
        <div className="toggle-row">
          <LockSimpleOpen className="ic" />
          <div>
            <b>Permitir exceder o limite</b>
            <small>A venda passa mesmo quando o cliente já usou todo o crédito.</small>
          </div>
          <Switch checked={!!f.permite_exceder_limite} onChange={(v) => set("permite_exceder_limite", v)} label="Permitir exceder o limite" />
        </div>
      </section>
    )}

    {rota === "clientes" && (
      <section className="fsec reveal" id="s-venda" {...de("credito")} data-testid="cliente-venda">
        <header>
          <h2>Venda</h2>
          <p>Em espera avisa na venda e segue; bloqueado impede gerar a venda (o orçamento continua livre) e só o gerente libera.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Situação para vender" error={err("venda_situacao")}>
            <Select
              value={f.venda_situacao ?? "liberado"}
              onChange={(e) => set("venda_situacao", e.target.value as never)}
              options={[
                { value: "liberado", label: "Liberado" },
                { value: "em_espera", label: "Em espera (avisa)" },
                { value: "bloqueado", label: "Bloqueado (impede)" },
              ]}
              aria-label="Situação para vender"
              data-testid="venda-situacao"
            />
          </Field>
          {f.venda_situacao === "liberado" && !!existente.data?.venda_situacao && existente.data.venda_situacao !== "liberado" && (
            <Field label="Código de gerente" req span={2} error={err("venda_codigo_gerente")} hint="Só o gerente tira o cliente da espera ou do bloqueio.">
              <Input type="password" value={f.venda_codigo_gerente ?? ""} onChange={(e) => set("venda_codigo_gerente", e.target.value)} autoComplete="off" aria-label="Código de gerente" data-testid="venda-codigo-gerente" />
            </Field>
          )}
          {(f.venda_situacao ?? "liberado") !== "liberado" && (
            <>
              <Field label="Motivo" req span={2} error={err("venda_motivo")}>
                <Input value={f.venda_motivo ?? ""} maxLength={300} onChange={(e) => set("venda_motivo", e.target.value)} placeholder="Ex.: cheque devolvido" aria-label="Motivo" data-testid="venda-motivo" />
              </Field>
              <Field label="Liberar em" error={err("venda_libera_em")} hint="Nessa data volta a liberado sozinho.">
                <Input type="date" value={f.venda_libera_em ?? ""} onChange={(e) => set("venda_libera_em", e.target.value)} aria-label="Liberar em" data-testid="venda-libera-em" />
              </Field>
            </>
          )}
        </div>
      </section>
    )}

    {rota === "fornecedores" && ((condicoes.data?.length ?? 0) > 0 || opcoesFalharam(condicoes)) && (
      <section className="fsec reveal" id="s-cond" {...de("credito")}>
        <header>
          <h2>Pagamento</h2>
          <p>A condição de pagamento que as compras deste fornecedor usam.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Condição de pagamento padrão (compra)" span={2} hint="Preenche as vendas e compras novas; dá para trocar no documento.">
            {condicoes.data && (
              <Select
                value={f.condicao_pagamento_id ?? ""}
                onChange={(e) => set("condicao_pagamento_id", e.target.value)}
                placeholder="Nenhuma"
                options={(condicoes.data ?? []).filter((c) => c.ativa || c.id === f.condicao_pagamento_id).map((c) => ({ value: c.id, label: c.nome }))}
                aria-label="Condição de pagamento padrão"
                data-testid="condicao-padrao"
              />
            )}
            <ErroCondicoes />
          </Field>
        </div>
      </section>
    )}

    {rota === "fornecedores" && (
      <section className="fsec reveal" id="s-compra" {...de("credito")}>
        <header>
          <h2>Compras</h2>
          <p>Em espera avisa ao comprar; bloqueado não deixa gravar compra nem gerar compra da cotação. Compras já gravadas não mudam.</p>
        </header>
        <div className="fgrid g4">
          <Field label="Situação para compras" error={err("compra_situacao")}>
            <Select
              value={f.compra_situacao ?? "liberado"}
              onChange={(e) => set("compra_situacao", e.target.value as "liberado" | "em_espera" | "bloqueado")}
              options={[{ value: "liberado", label: "Liberado" }, { value: "em_espera", label: "Em espera" }, { value: "bloqueado", label: "Bloqueado" }]}
              aria-label="Situação para compras"
              data-testid="compra-situacao"
            />
          </Field>
          {(f.compra_situacao ?? "liberado") !== "liberado" && (
            <>
              <Field label="Motivo" req error={err("compra_motivo")} span={2}>
                <Input maxLength={300} value={f.compra_motivo ?? ""} onChange={(e) => set("compra_motivo", e.target.value)} placeholder="Ex.: atraso na entrega" aria-label="Motivo" data-testid="compra-motivo" />
              </Field>
              <Field label="Libera em" error={err("compra_libera_em")} hint="Opcional: nesta data volta a liberado sozinho.">
                <Input type="date" value={f.compra_libera_em ?? ""} onChange={(e) => set("compra_libera_em", e.target.value)} aria-label="Libera em" data-testid="compra-libera-em" />
              </Field>
            </>
          )}
        </div>
      </section>
    )}

    {rota !== "transportadoras" && (
      <section className="fsec" id="s-extra" {...de("credito")}>
        <header>
          <h2>Campos extras</h2>
          <p>
            Campos personalizados da sua empresa. <Link to="/cadastros/auxiliares">Configurar campos</Link>
          </p>
        </header>
        {opcoesFalharam(extras) ? (
          <ErroOpcoes q={extras} oque="os campos extras" />
        ) : (extras.data ?? []).length === 0 ? (
          <p className="muted small">Nenhum campo extra configurado para {cfg.plural}.</p>
        ) : (
          <div className="fgrid g4">
            {(extras.data ?? []).map((c) => {
              const v = (f.campos_extras ?? {})[c.id] as string | number | boolean | undefined;
              const on = (val: string) => set("campos_extras", { ...(f.campos_extras ?? {}), [c.id]: val });
              return (
                <Field key={c.id} label={c.nome} req={c.obrigatorio} error={err(`campos_extras.${c.id}`)}>
                  {c.tipo === "lista" ? (
                    <Select value={String(v ?? "")} onChange={(e) => on(e.target.value)} placeholder="Selecione" options={c.opcoes.map((o) => ({ value: o, label: o }))} />
                  ) : c.tipo === "sim_nao" ? (
                    <Select value={v === true ? "sim" : v === false ? "nao" : String(v ?? "")} onChange={(e) => on(e.target.value)} placeholder="Selecione" options={[{ value: "sim", label: "Sim" }, { value: "nao", label: "Não" }]} />
                  ) : (
                    <Input type={c.tipo === "data" ? "date" : "text"} inputMode={c.tipo === "numero" ? "decimal" : undefined} value={v === undefined ? "" : String(v)} onChange={(e) => on(c.tipo === "cnpj" ? limparCNPJ(e.target.value) : e.target.value)} />
                  )}
                </Field>
              );
            })}
          </div>
        )}
      </section>
    )}

    {rota !== "transportadoras" && (
      <section className="fsec" id="s-anexos" {...de("anexos")}>
        <header>
          <h2>{rota === "clientes" ? "Foto e anexos" : "Anexos"}</h2>
          <p>{rota === "clientes" ? "Foto JPG, PNG ou GIF até 5 MB. " : ""}Anexos até 5 MB cada.</p>
        </header>
        <div className="drops" style={rota === "clientes" ? undefined : { gridTemplateColumns: "1fr" }}>
          {rota === "clientes" && (
            <label className="photo">
              {fotoPrevia ? <img src={fotoPrevia} alt="" /> : <Camera className="ic" />}
              <span>{foto ? "Trocar foto" : id && existente.data?.foto_id ? "Foto salva · trocar" : "Foto"}</span>
              <input type="file" accept="image/*" hidden onChange={(e) => setFoto(e.target.files?.[0] ?? null)} />
            </label>
          )}
          <label className="drop">
            <Paperclip className="ic" />
            <div>
              <b>Escolha arquivos para anexar</b>
              <small>{id ? "Os já enviados ficam na ficha." : "Eles são enviados ao salvar."}</small>
            </div>
            <input type="file" multiple hidden onChange={(e) => setPendentes((p) => [...p, ...Array.from(e.target.files ?? [])])} />
          </label>
        </div>
        {pendentes.length > 0 && (
          <ul className="mini-list" style={{ marginTop: 10 }}>
            {pendentes.map((a, i) => (
              <li key={i} style={{ gridTemplateColumns: "1fr auto" }}>
                <span>{a.name}</span>
                <button className="icon-btn rm" type="button" onClick={() => setPendentes((p) => p.filter((_, j) => j !== i))} aria-label="Remover">
                  <X className="ic" />
                </button>
              </li>
            ))}
          </ul>
        )}
      </section>
    )}

    <section className="fsec" id="s-obs" {...de("anexos")}>
      <header>
        <h2>Observações</h2>
        <p>Visível só para a sua equipe.</p>
      </header>
      <textarea rows={4} value={f.observacoes ?? ""} onChange={(e) => set("observacoes", e.target.value)} placeholder="Ex.: entregar só pela manhã" aria-label="Observações" />
      {rota === "clientes" && (
        <label className="f" style={{ marginTop: 12 }}>
          <span>Aviso na venda</span>
          <textarea rows={2} maxLength={300} value={f.aviso_venda ?? ""} onChange={(e) => set("aviso_venda", e.target.value)} placeholder="Ex.: cliente com pendência no financeiro" aria-label="Aviso na venda" />
          <small className="hint">Aparece ao escolher o cliente num orçamento ou venda. Só avisa, não bloqueia.</small>
        </label>
      )}
    </section>
    </>
  );

  if (emEtapas) {
    const visiveis = et.visiveis.map((e) => e.id);
    return (
      <Assistente
        titulo={`Nov${cfg.artigo} ${cfg.nome}`}
        et={et}
        onCompleto={embutido ? undefined : irCompleto}
        sujo={sujoNovo}
        onFechar={() => (embutido ? embutido.aoFechar() : nav({ to: `/cadastros/${rota}` }))}
        aoAvancar={(de) => {
          const d = limparCNPJ(f.documento);
          if (de.id === "documento" && !semDoc && f.tipo_pessoa === "PJ" && validarCNPJ(d) && cnpjBuscado.current !== d) {
            cnpjBuscado.current = d;
            buscarCNPJ({ etapas: true });
          }
        }}
        salvar={() => salvar()}
        salvarNovo={embutido ? undefined : () => salvar(true)}
        salvando={salvando}
        rotuloSalvar={`Salvar ${cfg.nome}`}
        revisao={{
          id: "revisao",
          conteudo: <RevisaoPessoa rota={rota} f={f} foto={foto} anexos={pendentes} extras={extras.data ?? []} vendedor={(vendedores.data ?? []).find((v) => v.value === f.vendedor_id)?.label} semDoc={semDoc} etapasVisiveis={visiveis} onEditar={et.irPara} />,
        }}
      >
        <EtapaDocumento
          rota={rota}
          f={f}
          semDoc={semDoc}
          erro={err("documento")}
          duplicado={duplicado}
          consultando={consultando}
          conferencia={conferencia}
          alfa={alfa}
          setAlfa={setAlfa}
          onDocumento={setDocumento}
          onTipo={alterarTipo}
          onSemDoc={(v) => {
            setSemDoc(v);
            if (v) setF((x) => ({ ...x, documento: "" }));
          }}
          onEstrangeiro={() => {
            setSemDoc(true);
            setF((x) => ({ ...x, tipo_pessoa: "EX", orgao_publico: x.orgao_publico === undefined ? undefined : false, documento: x.tipo_pessoa === "EX" ? x.documento : "" }));
            et.irPara("dados");
          }}
          onOutroDocumento={() => {
            setDocumento("");
            setTimeout(() => document.querySelector<HTMLElement>("[data-testid=etapa-documento]")?.focus(), 0);
          }}
        />
        <div className={buscando ? "asst-buscando" : undefined} aria-busy={buscando}>
          <div className="asst-etapa" data-etapa="dados">
            {buscando && (
              <div className="asst-note info" role="status">
                <Spinner label="Buscando" />
                <div>Buscando os dados do CNPJ na Receita…</div>
              </div>
            )}
            {cnpjAviso && !buscando && (
              <div className="asst-note warn" role="status" data-testid="cnpj-aviso">
                <Warning />
                <div>{cnpjAviso}</div>
              </div>
            )}
            <DocumentoEscolhido f={f} semDoc={semDoc} onAlterar={() => et.irPara("documento")} />
          </div>
          {corpo}
        </div>
      </Assistente>
    );
  }

  return (
    <section className="view-form">
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={id ? `/cadastros/${rota}/${id}` : `/cadastros/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {id ? existente.data?.nome : cfg.titulo}
            </Link>
          </div>
          <h1>{id ? `Editar ${cfg.nome}` : `Nov${cfg.artigo} ${cfg.nome}`}</h1>
        </div>
        {!id && ROTAS_EM_ETAPAS.includes(rota) && (
          <button className="btn ghost" type="button" onClick={voltarEtapas} style={{ marginLeft: "auto" }}>
            <ListChecks className="ic" /> Usar o passo a passo
          </button>
        )}
      </div>

      <div className="form-layout">
        <nav className="form-nav reveal" aria-label="Seções">
          {secoes.map(([s, l, n]) => (
            <a key={s} {...linkSecao(s)} className={secao === s ? "on" : ""}>
              {l} {n !== undefined && <Num n={n} className="count" />}
            </a>
          ))}
        </nav>

        <div className="form-body">{corpo}</div>
      </div>

      <div className="savebar">
        <span className="muted">{Object.keys(erros).length ? <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span> : id ? `Editando #${existente.data?.codigo}` : "Preencha e salve"}</span>
        <div className="actions">
          <Link to={id ? `/cadastros/${rota}/${id}` : `/cadastros/${rota}`} className="btn ghost">
            Cancelar
          </Link>
          {!id && (
            <button className="btn" onClick={() => salvar(true)} disabled={salvando}>
              Salvar e novo
            </button>
          )}
          <button className="btn primary" onClick={() => salvar()} disabled={salvando} data-testid="salvar">
            {salvando ? "Salvando…" : `Salvar ${cfg.nome}`} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
    </section>
  );

  function situacaoVendedor() {
    return (
      <>
        <Field label="Situação">
          <Select value={f.ativo === false ? "false" : "true"} onChange={(e) => set("ativo", e.target.value === "true")} options={[{ value: "true", label: "Ativo" }, { value: "false", label: "Inativo" }]} />
        </Field>
        {rota !== "transportadoras" && (
          <Field label="Vendedor / responsável">
            <Select value={f.vendedor_id ?? ""} onChange={(e) => { setVendedorEditado(true); set("vendedor_id", e.target.value || undefined); }} placeholder="Nenhum" options={vendedores.data ?? []} />
            <ErroOpcoes q={vendedores} oque={OQUE.vendedores} />
          </Field>
        )}
      </>
    );
  }
}

