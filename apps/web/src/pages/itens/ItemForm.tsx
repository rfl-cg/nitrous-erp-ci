import { novoId } from "../../lib/id";
import { CampoCEST, CampoCFOP, buscaNCM } from "../../ui/CodigosOficiais";
import { useLinhasComId } from "../../lib/useLinhasComId";
import { useConfigGerais } from "../../lib/gerais";
import { msgFixa, msgCampos } from "../../lib/erro";
import { unitario } from "../itens/comum";
import { acaoConflitoDeEdicao, acaoDoConflito } from "../../lib/versao-edicao";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowLeft, ArrowsClockwise, Barcode, CaretLeft, CaretRight, Image, Plus, Star, Storefront, Trash, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useSaidaSegura } from "../../lib/saida-segura";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { brl } from "../../lib/format";
import { capitalizar } from "../../lib/datas";
import { useUrlLocal } from "../../lib/imagem";
import { api, useCan, useMe } from "../../lib/session";
import { SaldoPorLote } from "../estoque/loteComum";
import { SecaoEmbalagens } from "./SecaoEmbalagens";
import { FotoVariacao } from "./FotoVariacao";
import { useModoUI } from "../../shell/modo-ui";
import { EstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { TagsProduto } from "../marketing/Etiquetas";
import { Field, Input, Num, Select, Spinner, Switch, useToast, ThAcoes } from "../../ui/ui";
import { CelulaProduto, LinhaProduto } from "../../ui/LinhaProduto";
import { EntradaNumeroExtra } from "../cadastros/FiltroCampoExtra";
import { detalheNaoEncontrado, ErroApoio, ErroCarregar, erroDoDetalhe, NaoEncontrado } from "../../ui/ErroCarregar";
import { BuscaSelect, nomeGrupo, ORIGENS, PERM_VER_CUSTO_ITEM, TIPOS, useExtras, useGrades, useGrupos, useImagem, useTabelas, useUnidades, type TipoItemRota } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { linkSecao } from "../../lib/secao";
import { useSecaoVisivel } from "../../lib/secao-visivel";
import { buscarFornecedores, useGruposTrib, useLojas, useNaturezas } from "../../lib/listas-apoio";
import { apiNum, n2, parseNum, virgula } from "../../lib/numeros";
import { useAtalhoSalvar } from "../../lib/atalhos";
import { OCULTO, oculto } from "../../ui/Protegido";
import { SelectBusca } from "../../ui/SelectBusca";

type Preco = { lucro: string; valor: string; gravado?: boolean };
type Var = { chave: string; id?: string; variacao: string; codigo: string; codigo_barras: string; valor: string; estoque: Record<string, string> };
type LojaSel = { minimo: string; maximo: string; atual: string };
type ControleLote = { ativo: boolean; alerta_dias: string; saida: "fefo" | "fifo"; vencido: "bloquear" | "avisar"; validade_obrigatoria: boolean };
const loteVazio = (): ControleLote => ({ ativo: false, alerta_dias: "30", saida: "fefo", vencido: "bloquear", validade_obrigatoria: true });
type Form = {
  controle_lote: ControleLote;
  nome: string;
  codigo: string;
  codigo_barras: string;
  grupo_id: string;
  unidade_id: string;
  unidade_compra_id: string;
  fator_compra: string;
  ativo: boolean;
  movimenta_estoque: boolean;
  emite_nota: boolean;
  vendido_separado: boolean;
  possui_variacoes: boolean;
  possui_composicao: boolean;
  estoque_proprio_kit: boolean;
  comissao_pct: string;
  custo: string;
  despesas_acessorias: string;
  outras_despesas: string;
  valor_venda: string;
  peso_bruto: string;
  peso_liquido: string;
  largura: string;
  altura: string;
  comprimento: string;
  descricao: string;
  aviso_venda: string;
  localizacao: string;
  garantia_meses: string;
  garantia_fornecedor_meses: string;
  ncm: string;
  ncm_desc: string;
  cest: string;
  origem: string;
  cod_beneficio: string;
  fci: string;
  produto_especifico: string;
  regras_fiscais: Schemas["RegraFiscal"][];
  fiscal_servico: Schemas["FiscalServico"];
  campos_extras: Record<string, unknown>;
  precos: Record<string, Preco>;
  lojas: Record<string, LojaSel>;
  fornecedores: { fornecedor_id: string; nome: string; codigo_no_fornecedor: string; prazo_dias: string; qtd_minima: string; preco: string }[];
  componentes: { item_id: string; nome: string; quantidade: string; /** só para a linha mostrar */ foto_id?: string | null }[];
  variacoes: Var[];
};

const vazio = (): Form => ({
  nome: "",
  codigo: "",
  codigo_barras: "",
  grupo_id: "",
  unidade_id: "",
  unidade_compra_id: "",
  fator_compra: "1",
  ativo: true,
  movimenta_estoque: true,
  emite_nota: true,
  vendido_separado: true,
  possui_variacoes: false,
  possui_composicao: false,
  estoque_proprio_kit: false,
  comissao_pct: "",
  custo: "",
  despesas_acessorias: "",
  outras_despesas: "",
  valor_venda: "",
  peso_bruto: "",
  peso_liquido: "",
  largura: "",
  altura: "",
  comprimento: "",
  descricao: "",
  aviso_venda: "",
  localizacao: "",
  garantia_meses: "",
  garantia_fornecedor_meses: "",
  controle_lote: loteVazio(),
  ncm: "",
  ncm_desc: "",
  cest: "",
  origem: "0",
  cod_beneficio: "",
  fci: "",
  produto_especifico: "nao",
  regras_fiscais: [],
  fiscal_servico: {},
  campos_extras: {},
  precos: {},
  lojas: {},
  fornecedores: [],
  componentes: [],
  variacoes: [],
});

const br = (s?: string | null) => (s ? n2(s) : "");
const brQ = (s?: string | null) => {
  const n = parseNum(s ?? "");
  return Number.isFinite(n) ? virgula(String(n)) : "";
};

function doItem(d: Schemas["Item"]): Form {
  const f = vazio();
  return {
    ...f,
    nome: d.nome,
    codigo: d.codigo,
    codigo_barras: d.codigo_barras,
    grupo_id: d.grupo_id ?? "",
    unidade_id: d.unidade_id ?? "",
    unidade_compra_id: d.unidade_compra_id ?? "",
    fator_compra: brQ(d.fator_compra) || "1",
    ativo: d.ativo,
    movimenta_estoque: d.movimenta_estoque,
    emite_nota: d.emite_nota,
    vendido_separado: d.vendido_separado,
    possui_variacoes: d.possui_variacoes,
    possui_composicao: d.possui_composicao,
    estoque_proprio_kit: d.estoque_proprio_kit,
    comissao_pct: br(d.comissao_pct),
    custo: unitario(d.custo),
    despesas_acessorias: br(d.despesas_acessorias),
    outras_despesas: br(d.outras_despesas),
    valor_venda: unitario(d.valor_venda),
    peso_bruto: brQ(d.peso_bruto),
    peso_liquido: brQ(d.peso_liquido),
    largura: brQ(d.largura),
    altura: brQ(d.altura),
    comprimento: brQ(d.comprimento),
    descricao: d.descricao,
    aviso_venda: d.aviso_venda ?? "",
    localizacao: d.localizacao ?? "",
    garantia_meses: d.garantia_meses ? String(d.garantia_meses) : "",
    garantia_fornecedor_meses: d.garantia_fornecedor_meses ? String(d.garantia_fornecedor_meses) : "",
    controle_lote: d.controle_lote ? { ...d.controle_lote, alerta_dias: String(d.controle_lote.alerta_dias) } : loteVazio(),
    ncm: d.ncm,
    cest: d.cest,
    origem: d.origem === null || d.origem === undefined ? "" : String(d.origem),
    cod_beneficio: d.cod_beneficio,
    fci: d.fci,
    produto_especifico: d.produto_especifico || "nao",
    regras_fiscais: d.regras_fiscais ?? [],
    fiscal_servico: d.fiscal_servico ?? {},
    campos_extras: d.campos_extras ?? {},
    precos: Object.fromEntries(d.precos.map((p) => [p.tabela_id, { lucro: n2(p.lucro_pct), valor: unitario(p.valor), gravado: true }])),
    lojas: Object.fromEntries(d.lojas.map((l) => [l.loja_id, { minimo: brQ(l.minimo), maximo: brQ(l.maximo), atual: brQ(l.atual) }])),
    fornecedores: d.fornecedores.map((x) => ({ fornecedor_id: x.fornecedor_id, nome: x.nome ?? "", codigo_no_fornecedor: x.codigo_no_fornecedor ?? "", prazo_dias: x.prazo_dias == null ? "" : String(x.prazo_dias), qtd_minima: brQ(x.qtd_minima), preco: brQ(x.preco) })),
    componentes: d.componentes.map((c) => ({ item_id: c.item_id, nome: c.nome ?? "", quantidade: brQ(c.quantidade), foto_id: c.foto_id })),
    variacoes: d.variacoes.map((v) => ({
      chave: v.id ?? novoId(),
      id: v.id,
      variacao: v.variacao,
      codigo: v.codigo ?? "",
      codigo_barras: v.codigo_barras ?? "",
      valor: v.valor ? unitario(v.valor) : "",
      estoque: Object.fromEntries((v.estoque ?? []).map((e) => [e.loja_id, brQ(e.atual)])),
    })),
  };
}

/** Padrões do cadastro novo: a unidade padrão (só produto) e todas as lojas marcadas. Só o que `so` pede e que já chegou (UX-47). */
/** CEL-09B: em que parte do cadastro no celular está o campo que o servidor recusou. */
const PARTE_DO_ERRO: [RegExp, string][] = [
  [/^(nome|codigo$|codigo_barras|grupo_id|unidade_id|unidade_compra_id|fator_compra|comissao_pct|localizacao|valor_venda|custo)/, "dados"],
  [/^(precos|despesas_acessorias|outras_despesas)/, "precos"],
  [/^(controle_lote|lojas\[)/, "estoque"],
  [/^(ncm|cest|origem|cod_beneficio|fci|fiscal|regras_fiscais|produto_especifico)/, "impostos"],
  [/^variacoes/, "variacoes"],
  [/^(componentes|estoque_proprio_kit)/, "composicao"],
  [/^(peso_|largura|altura|comprimento|campos_extras|descricao|garantia|aviso_venda)/, "detalhes"],
  [/^(fornecedores|lojas)/, "fornecedores"],
];
const partesDosErros = (erros: Record<string, string>) => new Set(Object.keys(erros).map((k) => PARTE_DO_ERRO.find(([re]) => re.test(k))?.[1] ?? "dados"));
const ORDEM_DAS_PARTES = ["dados", "precos", "estoque", "impostos", "variacoes", "composicao", "fotos", "detalhes", "fornecedores"];

function padroesNovo(produto: boolean, lojas: Schemas["Loja"][] | undefined, unidades: Schemas["Unidade"][] | undefined, so = { lojas: true, unidade: true }): Partial<Form> {
  return {
    ...(so.unidade && unidades ? { unidade_id: produto ? (unidades.find((u) => u.padrao)?.id ?? "") : "" } : {}),
    ...(so.lojas && lojas ? { lojas: Object.fromEntries(lojas.map((l) => [l.id, { minimo: "", maximo: "", atual: "" }])) } : {}),
  };
}

const ItemFormCelular = lazy(() => import("./celular/ItemFormCelular"));
const SecaoAlternativos = lazy(() => import("./SecaoAlternativos").then((m) => ({ default: m.SecaoAlternativos })));

export function ItemForm({ rota, id }: { rota: TipoItemRota; id?: string }) {
  const gerais = useConfigGerais();
  const casasValores = gerais.data?.casas_valores ?? 2; // sem a configuração, o padrão de hoje (2); a faixa de apoio avisa e o arredondamento não muda
  const cfg = TIPOS[rota];
  const produto = rota === "produtos";
  const can = useCan();
  const me = useMe();
  // SEG-47: gerar código gasta um número da sequência da empresa; o servidor exige criar ou editar produto ou serviço (a mesma permissão), então quem só vê não vê o botão
  const podeGerarCodigo = can("itens.produtos.criar|itens.produtos.editar|itens.servicos.criar|itens.servicos.editar");
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const lojas = useLojas();
  const unidades = useUnidades();
  const grupos = useGrupos();
  const tabelas = useTabelas();
  const grades = useGrades();
  const extras = useExtras(cfg.tipo);
  const existente = useQuery({ queryKey: [rota, "item", id], enabled: !!id, queryFn: () => api.call(api.client.GET(`/${rota}/{id}` as "/produtos/{id}", { params: { path: { id: id! } } })) });
  const semComissao = oculto(existente.data, "comissao"); // PERM-17
  // custo-escrita-59: ao editar, quem não vê o custo (permissão ou regra de campo) não o informa; no cadastro novo, o custo é o que a própria pessoa digita
  const verCustos = id
    ? can(cfg.perm + ".editar") && can(PERM_VER_CUSTO_ITEM) && !oculto(existente.data, "custo")
    : can(cfg.perm + ".criar");

  const [f, setF] = useState<Form>(vazio);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const [alterando, setAlterando] = useState(false);
  const emGravacao = useRef(false);
  // o reenvio do cadastro novo depois de a resposta se perder usa a mesma chave e não cria outro item
  const intencao = useIntencaoDaTela(`item:${rota}`);
  const [fotosNovas, setFotosNovas] = useState<File[]>([]);
  const celular = useModoUI() === "celular";
  const [parte, setParte] = useState("dados");
  /** fotos escolhidas para variações ainda não salvas, por `chave` da linha */
  const [fotosVar, setFotosVar] = useState<Record<string, File>>({});
  const [gradesSel, setGradesSel] = useState<Record<string, string[]>>({});
  const [carregado, setCarregado] = useState(false);
  const [versao, setVersao] = useState<string>();
  // ROB-21: foto do formulário assim que os valores iniciais assentam; só o que mudar depois suja a tela (sem toque, não pergunta ao sair)
  const [baseForm, setBaseForm] = useState<string | null>(null);
  useEffect(() => setBaseForm(carregado ? JSON.stringify(f) : null), [carregado]); // eslint-disable-line react-hooks/exhaustive-deps -- a base da saída segura é o formulário no instante em que carregou, não a cada edição
  const irParaErro = useIrParaErro();
  const saida = useSaidaSegura(carregado && baseForm !== null && (JSON.stringify(f) !== baseForm || fotosNovas.length > 0 || f.variacoes.some((v) => fotosVar[v.chave])));

  // valores iniciais: item existente ou padrões (unidade padrão, todas as lojas)
  const padroesAplicados = useRef({ lojas: false, unidade: false });
  useEffect(() => {
    if (carregado) return;
    if (id && existente.data) {
      setF(doItem(existente.data));
      setVersao(existente.data.atualizado_em);
      setCarregado(true);
    } else if (!id && (lojas.data || lojas.isError) && (unidades.data || unidades.isError)) {
      // UX-47: lojas ou unidades que falharam não seguram o formulário no giro: ele abre sem o padrão (nenhuma loja marcada, sem unidade)
      // e a faixa de apoio avisa; o padrão entra assim que a consulta voltar (efeito abaixo).
      setF((x) => ({ ...x, ...padroesNovo(produto, lojas.data, unidades.data), movimenta_estoque: produto }));
      padroesAplicados.current = { lojas: !!lojas.data, unidade: !!unidades.data };
      setCarregado(true);
    }
  }, [id, existente.data, lojas.data, lojas.isError, unidades.data, unidades.isError, carregado, produto]);
  // UX-47: o «Tentar de novo» da faixa trouxe as lojas ou a unidade depois de o formulário abrir: entram os mesmos padrões do novo cadastro,
  // uma vez só, e a base da saída segura os acompanha quando a pessoa ainda não tinha mexido em nada (senão o formulário limpo viraria «alterado»).
  useEffect(() => {
    if (id || !carregado) return;
    const falta = { lojas: !!lojas.data && !padroesAplicados.current.lojas, unidade: !!unidades.data && !padroesAplicados.current.unidade };
    if (!falta.lojas && !falta.unidade) return;
    const novo = { ...f, ...padroesNovo(produto, lojas.data, unidades.data, falta) };
    if (JSON.stringify(f) === baseForm) setBaseForm(JSON.stringify(novo));
    setF(novo);
    padroesAplicados.current = { lojas: padroesAplicados.current.lojas || falta.lojas, unidade: padroesAplicados.current.unidade || falta.unidade };
  }, [lojas.data, unidades.data]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando a consulta traz dado novo; f e baseForm são lidos do instante

  const secao = useSecaoVisivel();

  const set = <K extends keyof Form>(k: K, v: Form[K]) => setF((x) => ({ ...x, [k]: v }));
  const err = (k: string) => erros[k];

  // ---------- preços ----------
  const custoFinal = (parseNum(f.custo) || 0) + (parseNum(f.despesas_acessorias) || 0) + (parseNum(f.outras_despesas) || 0);
  const lojasSel = Object.keys(f.lojas);
  const tabelasVisiveis = useMemo(() => (tabelas.data ?? []).filter((t) => t.ativo && t.lojas.some((l) => lojasSel.includes(l))), [tabelas.data, lojasSel.join()]); // eslint-disable-line react-hooks/exhaustive-deps -- lojasSel compara pelo conteúdo (o vetor vem novo a cada render)
  // sem o custo não há preço a sugerir: em branco, o servidor mantém o gravado
  // a tabela com o preço próprio de uma loja também fica em branco: o produto sem preço nela segue a padrão
  const precoDe = (t: Schemas["TabelaPreco"]): Preco => f.precos[t.id] ?? (verCustos && !t.preco_da_loja ? { lucro: n2(t.lucro_pct), valor: unitario(custoFinal * (1 + parseNum(t.lucro_pct) / 100), casasValores) } : { lucro: "", valor: "" });
  // tabela de loja sem acesso: o preço já gravado do item não muda (o servidor recusa outro)
  const travada = (t: Schemas["TabelaPreco"], precos = f.precos) => !!id && !t.pode_alterar && !!precos[t.id]?.gravado;
  const semSugestao = (t: Schemas["TabelaPreco"]) => !!t.preco_da_loja && !parseNum(t.lucro_pct);
  const mudarCusto = (k: "custo" | "despesas_acessorias" | "outras_despesas", v: string) => {
    setF((x) => {
      const nx = { ...x, [k]: v };
      const cf = (parseNum(nx.custo) || 0) + (parseNum(nx.despesas_acessorias) || 0) + (parseNum(nx.outras_despesas) || 0);
      // custo mudou: mantém a margem de cada tabela e recalcula o preço
      const precos: Record<string, Preco> = {};
      for (const t of tabelasVisiveis) {
        if (travada(t, x.precos)) {
          precos[t.id] = x.precos[t.id];
          continue;
        }
        const atual = x.precos[t.id] ?? { lucro: t.preco_da_loja ? "" : n2(t.lucro_pct), valor: "" };
        const l = parseNum(atual.lucro);
        precos[t.id] = { lucro: atual.lucro, valor: Number.isFinite(l) ? unitario(cf * (1 + l / 100), casasValores) : atual.valor };
      }
      return { ...nx, precos };
    });
  };
  const mudarLucro = (t: string, v: string) => setF((x) => ({ ...x, precos: { ...x.precos, [t]: { lucro: v, valor: Number.isFinite(parseNum(v)) ? unitario(custoFinal * (1 + parseNum(v) / 100), casasValores) : x.precos[t]?.valor ?? "" } } }));
  const mudarValor = (t: string, v: string) =>
    setF((x) => ({ ...x, precos: { ...x.precos, [t]: { valor: v, lucro: custoFinal > 0 && Number.isFinite(parseNum(v)) ? n2((parseNum(v) / custoFinal - 1) * 100) : x.precos[t]?.lucro ?? "" } } }));
  const aplicarSugeridas = () => setF((x) => ({ ...x, precos: Object.fromEntries(tabelasVisiveis.map((t) => [t.id, travada(t, x.precos) || semSugestao(t) ? x.precos[t.id] : { lucro: n2(t.lucro_pct), valor: unitario(custoFinal * (1 + parseNum(t.lucro_pct) / 100), casasValores) }])) }));
  const comPreco = tabelasVisiveis.filter((t) => !t.preco_da_loja || precoDe(t).valor);
  const margemMedia = comPreco.length ? comPreco.reduce((s, t) => s + (parseNum(precoDe(t).lucro) || 0), 0) / comPreco.length : 0;

  // ---------- variações ----------
  const gerarCombinacoes = () => {
    const listas = Object.entries(gradesSel).filter(([, v]) => v.length);
    if (!listas.length) return toast("Selecione os valores das grades.", "erro");
    let combos: string[] = [""];
    for (const [, vals] of listas) combos = combos.flatMap((c) => vals.map((v) => (c ? `${c} · ${v}` : v)));
    setF((x) => {
      const existentes = new Map(x.variacoes.map((v) => [v.variacao.toLowerCase(), v]));
      return { ...x, variacoes: combos.map((c) => existentes.get(c.toLowerCase()) ?? { chave: novoId(), variacao: c, codigo: "", codigo_barras: "", valor: "", estoque: {} }) };
    });
  };
  const setVar = (i: number, patch: Partial<Var>) => setF((x) => ({ ...x, variacoes: x.variacoes.map((v, j) => (j === i ? { ...v, ...patch } : v)) }));

  const gerarCodigo = async (tipo: "interno" | "barras") => {
    try {
      const r = await api.call(api.client.POST("/itens/gerar-codigo", { params: { query: { tipo } } }));
      set(tipo === "interno" ? "codigo" : "codigo_barras", r.codigo);
    } catch (e) {
      toast(msgFixa(e, "Não foi possível gerar o código."), "erro");
    }
  };

  const alterar = async (fn: () => Promise<void>) => {
    if (emGravacao.current || !versao) return false;
    emGravacao.current = true;
    setAlterando(true);
    try {
      await fn();
      return true;
    } finally {
      emGravacao.current = false;
      setAlterando(false);
    }
  };

  // ---------- fotos ----------
  const fotos = existente.data?.fotos ?? [];
  const totalFotos = fotos.length + fotosNovas.length;
  const erroFoto = (e: unknown, mensagem: string) =>
    e instanceof ApiError ? toast(e.message, "erro", acaoConflitoDeEdicao(e)) : toast(mensagem, "erro");
  const alterarFotos = async (fn: () => Promise<void>) => {
    try {
      await alterar(fn);
    } catch (e) {
      erroFoto(e, "Não foi possível atualizar as fotos.");
    }
  };
  const atualizarFichaFotos = async () => {
    const { isError, error } = await existente.refetch();
    if (isError) toast(msgFixa(error, "Não foi possível consultar a ficha atualizada."), "erro");
  };
  const enviarFoto = (itemId: string, file: File, versao: string) =>
    api.upload<Schemas["FotoEnviada"]>(`/${rota}/${itemId}/fotos?${new URLSearchParams({ versao })}`, file);
  const enviarFotos = async (files: File[]) => {
    const livres = 10 - totalFotos;
    if (files.length > livres) toast(`Cada ${cfg.nome} aceita até 10 fotos.`, "erro");
    const lote = files.slice(0, Math.max(0, livres));
    if (!lote.length) return;
    if (!id) return setFotosNovas((x) => [...x, ...lote]);
    await alterarFotos(async () => {
      let atual = versao!;
      let enviada = false;
      for (const file of lote) {
        try {
          const foto = await enviarFoto(id, file, atual);
          atual = foto.atualizado_em;
          setVersao(atual);
          enviada = true;
        } catch (e) {
          erroFoto(e, "Foto não enviada.");
          if (acaoDoConflito(e)) break;
        }
      }
      if (enviada) await atualizarFichaFotos();
    });
  };
  const ordenarFotos = (ids: string[]) => alterarFotos(async () => {
    const { response } = await api.callResposta(api.client.PUT(`/${rota}/{id}/fotos/ordem` as "/produtos/{id}/fotos/ordem", { params: { path: { id: id! } }, body: { ids, versao } }));
    const atual = response.headers.get("X-Atualizado-Em");
    if (atual) setVersao(atual);
    await atualizarFichaFotos();
  });
  const excluirFoto = (fid: string) => alterarFotos(async () => {
    const { response } = await api.callResposta(api.client.DELETE("/anexos/{id}", { params: { path: { id: fid }, query: { versao } } }));
    const atual = response.headers.get("X-Atualizado-Em");
    if (atual) setVersao(atual);
    await atualizarFichaFotos();
  });

  // ---------- foto por variação ----------
  // Não muda a versão do produto: a foto é da variação, e o envio não depende do que está digitado no cadastro.
  const fotosProprias = (vid?: string) => existente.data?.variacoes?.find((x) => x.id === vid)?.fotos_proprias ?? [];
  // acao-sem-aviso:ok só roda dentro de mudarFotoVariacao e de enviarFotosDasVariacoes, que avisam
  const excluirFotos = async (ids: string[]) => {
    for (const fid of ids) await api.call(api.client.DELETE("/anexos/{id}", { params: { path: { id: fid } } }));
  };
  /** A nova entra como única: envia primeiro e só depois apaga a anterior, para uma falha não deixar a variação sem foto. */
  // acao-sem-aviso:ok só roda dentro de mudarFotoVariacao e de enviarFotosDasVariacoes, que avisam
  const gravarFotoVariacao = async (vid: string, file: File) => {
    const anteriores = fotosProprias(vid).map((x) => x.id);
    await api.upload<Schemas["FotoEnviada"]>(`/${rota}/${vid}/fotos`, file);
    await excluirFotos(anteriores);
  };
  const mudarFotoVariacao = async (fn: () => Promise<void>) => {
    if (emGravacao.current) return;
    emGravacao.current = true;
    setAlterando(true);
    try {
      await fn();
    } catch (e) {
      erroFoto(e, "Não foi possível atualizar a foto da variação.");
    } finally {
      await atualizarFichaFotos();
      emGravacao.current = false;
      setAlterando(false);
    }
  };
  const semPendente = (chave: string) => setFotosVar(({ [chave]: _, ...resto }) => resto);
  const fotoDaVariacao = (v: Var) => (
    <FotoVariacao
      nome={v.variacao || "sem nome"}
      fotoId={existente.data?.variacoes?.find((x) => x.id === v.id)?.foto_id ?? fotos[0]?.id}
      propria={fotosProprias(v.id).length > 0}
      pendente={fotosVar[v.chave]}
      ocupada={salvando || alterando}
      podeEditar={can(`${cfg.perm}.editar`)}
      aoEscolher={(file) => (v.id ? mudarFotoVariacao(() => gravarFotoVariacao(v.id!, file)) : setFotosVar((x) => ({ ...x, [v.chave]: file })))}
      aoExcluir={() => (fotosVar[v.chave] ? semPendente(v.chave) : mudarFotoVariacao(() => excluirFotos(fotosProprias(v.id).map((x) => x.id))))}
    />
  );
  /** Depois de salvar: a variação nova já tem id (casado pelo nome) e pode receber a foto escolhida. */
  const enviarFotosDasVariacoes = async (salvo: Schemas["Item"]) => {
    const usadas = new Set(f.variacoes.map((v) => v.id).filter(Boolean));
    for (const v of f.variacoes) {
      const file = fotosVar[v.chave];
      if (!file) continue;
      const nova = v.id ?? salvo.variacoes?.find((x) => !usadas.has(x.id) && x.variacao.trim().toLowerCase() === v.variacao.trim().toLowerCase())?.id;
      if (!nova) {
        toast(`A foto da variação ${v.variacao} não foi enviada.`, "erro");
        continue;
      }
      usadas.add(nova);
      try {
        await gravarFotoVariacao(nova, file);
      } catch (e) {
        erroFoto(e, `A foto da variação ${v.variacao} não foi enviada.`);
      }
    }
  };

  // ---------- salvar ----------
  const corpo = (): Schemas["ItemInput"] => {
    const n = (s: string) => apiNum(s) || undefined;
    const body: Schemas["ItemInput"] = {
      nome: f.nome,
      codigo: f.codigo || undefined,
      codigo_barras: f.codigo_barras || undefined,
      grupo_id: f.grupo_id || undefined,
      unidade_id: f.unidade_id || undefined,
      unidade_compra_id: f.unidade_compra_id || undefined,
      fator_compra: n(f.fator_compra),
      ativo: f.ativo,
      movimenta_estoque: f.movimenta_estoque,
      emite_nota: f.emite_nota,
      vendido_separado: f.vendido_separado,
      possui_variacoes: f.possui_variacoes,
      possui_composicao: f.possui_composicao,
      estoque_proprio_kit: f.estoque_proprio_kit,
      comissao_pct: n(f.comissao_pct),
      custo: verCustos ? n(f.custo) : undefined,
      despesas_acessorias: verCustos ? n(f.despesas_acessorias) : undefined,
      outras_despesas: verCustos ? n(f.outras_despesas) : undefined,
      valor_venda: produto ? undefined : n(f.valor_venda),
      peso_bruto: n(f.peso_bruto),
      peso_liquido: n(f.peso_liquido),
      largura: n(f.largura),
      altura: n(f.altura),
      comprimento: n(f.comprimento),
      descricao: f.descricao || undefined,
      aviso_venda: f.aviso_venda,
      localizacao: produto && gerais.data?.localizacao_estoque ? f.localizacao : undefined, // chave desligada: o que está gravado fica
      garantia_meses: Math.min(120, Math.max(0, Math.trunc(Number(f.garantia_meses) || 0))),
      garantia_fornecedor_meses: Math.min(120, Math.max(0, Math.trunc(Number(f.garantia_fornecedor_meses) || 0))),
      controle_lote: produto && !f.possui_variacoes ? { ...f.controle_lote, alerta_dias: Math.max(0, Math.trunc(Number(f.controle_lote.alerta_dias) || 0)) } : undefined,
      ncm: f.ncm || undefined,
      cest: f.cest || undefined,
      origem: f.origem === "" ? undefined : Number(f.origem),
      cod_beneficio: f.cod_beneficio || undefined,
      fci: f.fci || undefined,
      produto_especifico: (f.produto_especifico || "nao") as Schemas["ItemInput"]["produto_especifico"],
      regras_fiscais: f.regras_fiscais.filter((r) => r.grupo_tributacao || r.natureza || r.cfop_interno || r.cfop_interestadual),
      fiscal_servico: produto ? undefined : f.fiscal_servico,
      campos_extras: f.campos_extras,
      lojas: Object.entries(f.lojas).map(([loja_id, l]) => ({ loja_id, minimo: n(l.minimo), maximo: n(l.maximo), atual: n(l.atual) })),
      // prazo, mínimo e preço: o campo mostra o que está cadastrado, então vazio limpa (null) e preenchido troca
      fornecedores: f.fornecedores.map((x) => ({
        fornecedor_id: x.fornecedor_id,
        codigo_no_fornecedor: x.codigo_no_fornecedor || undefined,
        prazo_dias: x.prazo_dias.trim() === "" || !Number.isFinite(Number(x.prazo_dias)) ? null : Math.trunc(Number(x.prazo_dias)),
        qtd_minima: apiNum(x.qtd_minima) || null,
        preco: apiNum(x.preco) || null,
      })),
      componentes: f.possui_composicao ? f.componentes.map((c) => ({ item_id: c.item_id, quantidade: apiNum(c.quantidade) || "0" })) : [],
      variacoes: f.possui_variacoes
        ? f.variacoes.map((v) => ({
            id: v.id,
            variacao: v.variacao,
            codigo: v.codigo || undefined,
            codigo_barras: v.codigo_barras || undefined,
            valor: n(v.valor),
            estoque: Object.keys(f.lojas).map((loja_id) => ({ loja_id, atual: n(v.estoque[loja_id] ?? "") })),
          }))
        : [],
      precos: produto ? tabelasVisiveis.map((t) => ({ tabela_id: t.id, valor: n(precoDe(t).valor) })) : [],
    };
    return body;
  };

  const salvar = async (eNovo = false) => {
    if (emGravacao.current || (id && !versao)) return;
    emGravacao.current = true;
    setSalvando(true);
    setErros({});
    try {
      const body = corpo();
      const salvo = id
        ? await api.call(api.client.PUT(`/${rota}/{id}` as "/produtos/{id}", { params: { path: { id } }, body: { ...body, versao } }))
        : await intencao(body, (chave) => api.call(api.client.POST(`/${rota}` as "/produtos", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      let atual = salvo.atualizado_em;
      for (const file of fotosNovas) {
        try {
          atual = (await enviarFoto(salvo.id, file, atual)).atualizado_em;
        } catch (e) {
          erroFoto(e, `A foto ${file.name} não foi enviada.`);
          if (acaoDoConflito(e)) break;
        }
      }
      if (f.possui_variacoes) await enviarFotosDasVariacoes(salvo);
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
      toast(id ? `${capitalizar(cfg.nome)} atualizado` : `${capitalizar(cfg.nome)} cadastrado`);
      if (eNovo) {
        setCarregado(false);
        setF(vazio());
        setFotosNovas([]);
        setFotosVar({});
        setParte("dados");
        window.scrollTo({ top: 0, behavior: "smooth" });
      } else {
        saida.liberar();
        nav({ to: `/itens/${rota}/${salvo.id}` });
      }
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(e.fields);
        const comErro = partesDosErros(e.fields);
        setParte((atual) => ORDEM_DAS_PARTES.find((p) => comErro.has(p)) ?? atual);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        irParaErro();
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      emGravacao.current = false;
      setSalvando(false);
    }
  };

  useAtalhoSalvar(salvar);

  // UX-25: a ficha não carregou; sem isto a tela ficava girando sem fim, sem dizer o que houve nem deixar tentar de novo.
  if (id && erroDoDetalhe(existente)) return <ErroCarregar q={existente} oque={`o cadastro do ${cfg.nome}`} />;
  // UX-30: 404 (link velho ou cadastro de outra empresa): sem isto o `carregado` nunca ficava verdadeiro e a tela girava sem fim.
  if (id && detalheNaoEncontrado(existente)) return <NaoEncontrado titulo={`${cfg.titulo.slice(0, -1)} não encontrado`} voltar={`/itens/${rota}`} />;
  if ((id && existente.isLoading) || !carregado) return <Spinner />;

  const unOpts = (unidades.data ?? []).map((u) => ({ value: u.id, label: `${u.nome} (${u.sigla})` }));
  const siglaVenda = unidades.data?.find((u) => u.id === f.unidade_id)?.sigla ?? "UN";
  const siglaCompra = unidades.data?.find((u) => u.id === f.unidade_compra_id)?.sigla;
  const grupoAtual = grupos.data?.find((g) => g.id === f.grupo_id);
  const secoes = (
    produto
      ? [
          ["s-dados", "Dados"],
          ["s-valores", "Valores"],
          ["s-estoque", "Estoque por loja"],
          ...(id && !f.possui_variacoes ? [["s-emb", "Embalagens"]] : []),
          ...(id && !f.possui_variacoes ? [["s-alt", "Alternativos"]] : []),
          ...(id ? [["s-tags", "Tags"]] : []),
          ["s-lote", "Lote e validade"],
          ["s-var", "Variações", f.possui_variacoes ? f.variacoes.length : undefined],
          ...(f.possui_composicao ? [["s-kit", "Composição", f.componentes.length]] : []),
          ["s-fiscal", "Fiscal"],
          ["s-det", "Detalhes"],
          ["s-fotos", "Fotos", totalFotos],
          ["s-forn", "Fornecedores e lojas"],
        ]
      : [
          ["s-dados", "Dados e valores"],
          ["s-det", "Detalhes"],
          ["s-fotos", "Fotos", totalFotos],
          ["s-fiscal", "Fiscal (NFS-e)"],
          ["s-forn", "Fornecedores e lojas"],
        ]
  ) as [string, string, number?][];

  const money = (k: "custo" | "despesas_acessorias" | "outras_despesas" | "valor_venda", label: string, hint?: string) => (
    <Field label={label} error={err(k)} hint={hint}>
      <div className="money">
        <i>R$</i>
        <Input className="num" inputMode="decimal" value={f[k]} onChange={(e) => (k === "valor_venda" ? set(k, e.target.value) : mudarCusto(k, e.target.value))} onBlur={(e) => e.target.value && (k === "valor_venda" ? set(k, unitario(e.target.value, casasValores)) : mudarCusto(k, k === "custo" ? unitario(e.target.value, casasValores) : n2(e.target.value)))} aria-label={label} />
      </div>
    </Field>
  );

  const cNome = (
    <Field label="Nome" req span={2} error={err("nome")}>
      <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} autoFocus={!id} data-testid="nome" />
    </Field>
  );
  const cCodigo = (
    <Field como="div" label="Código interno" error={err("codigo")} hint={!id && !f.codigo ? "Vazio = gerado ao salvar" : undefined}>
      <div className="inbtn">
        <Input className="mono" value={f.codigo} onChange={(e) => set("codigo", e.target.value)} aria-label="Código interno" />
        {podeGerarCodigo && (
          <button className="btn" type="button" onClick={() => gerarCodigo("interno")}>
            <ArrowsClockwise className="ic" />
            Gerar
          </button>
        )}
      </div>
    </Field>
  );
  const cBarras = (
    <Field como="div" label="Código de barras" error={err("codigo_barras")} hint="EAN-13 do fabricante ou gere um interno">
      <div className="inbtn">
        <Input className="mono" value={f.codigo_barras} onChange={(e) => set("codigo_barras", e.target.value)} aria-label="Código de barras" />
        {podeGerarCodigo && (
          <button className="btn" type="button" title="Gerar EAN interno" aria-label="Gerar código de barras" onClick={() => gerarCodigo("barras")}>
            <Barcode className="ic" />
          </button>
        )}
      </div>
    </Field>
  );
  const cGrupo = (
    <Field label="Grupo" error={err("grupo_id")}>
      <SelectBusca aria-label="Grupo" value={f.grupo_id} onChange={(e) => set("grupo_id", e.target.value)} placeholder="Sem grupo" options={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} />
    </Field>
  );
  const cUnidade = (
    <Field label="Unidade de venda" error={err("unidade_id")}>
      <Select aria-label="Unidade de venda" value={f.unidade_id} onChange={(e) => set("unidade_id", e.target.value)} placeholder="Selecione" options={unOpts} />
    </Field>
  );
  const cCompra = (
    <Field label="Compro em" error={err("fator_compra")} hint={siglaCompra ? `1 ${siglaCompra} = ${f.fator_compra || 1} ${siglaVenda} na entrada de compra` : "Mesma unidade da venda"}>
      <div className="inbtn">
        <select value={f.unidade_compra_id} onChange={(e) => set("unidade_compra_id", e.target.value)} style={{ borderRadius: "var(--radius) 0 0 var(--radius)" }} aria-label="Unidade de compra">
          <option value="">Igual à venda</option>
          {unOpts.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
        <Input className="num" value={f.fator_compra} onChange={(e) => set("fator_compra", e.target.value)} style={{ maxWidth: 70, borderRadius: "0 var(--radius) var(--radius) 0", marginLeft: -1 }} aria-label="Fator de conversão" disabled={!f.unidade_compra_id} />
      </div>
    </Field>
  );
  const cComissao = (
    <Field label="Comissão do vendedor" error={err("comissao_pct")}>
      <div className="money">
        <Input className="num" inputMode="decimal" value={f.comissao_pct} onChange={(e) => set("comissao_pct", e.target.value)} disabled={semComissao} placeholder={semComissao ? OCULTO : undefined} style={{ borderRadius: "var(--radius) 0 0 var(--radius)", textAlign: "right" }} aria-label="Comissão" />
        <i style={{ borderRadius: "0 var(--radius) var(--radius) 0", borderLeft: 0, borderRight: "1px solid var(--border-strong)" }}>%</i>
      </div>
    </Field>
  );
  const cLocalizacao = gerais.data?.localizacao_estoque && (
    <Field label="Localização" error={err("localizacao")} hint="Onde o produto fica (corredor, prateleira…)">
      <Input maxLength={60} value={f.localizacao} onChange={(e) => set("localizacao", e.target.value)} data-testid="localizacao" />
    </Field>
  );
  const cChaves = (
    <div className="toggles">
      {(
        [
          ["ativo", "Ativo"],
          ...(produto
            ? [
                ["movimenta_estoque", "Movimenta estoque"],
                ["emite_nota", "Emite nota fiscal"],
                ["vendido_separado", "Vendido separadamente"],
                ["possui_variacoes", "Tem variações (grade)"],
                ["possui_composicao", "É um kit (composição)"],
              ]
            : [["emite_nota", "Emite nota fiscal"]]),
        ] as [keyof Form, string][]
      ).map(([k, l]) => (
        <label key={k}>
          <Switch checked={f[k] as boolean} onChange={(v) => set(k, v as never)} label={l} />
          {l}
        </label>
      ))}
    </div>
  );

  // ---------- DADOS ----------
  const secDados = (
    <>
      <section className="fsec reveal" id="s-dados">
        <header>
          <h2>{produto ? "Dados" : "Dados e valores"}</h2>
          <p>{produto ? "Nome, códigos e como o produto se comporta no sistema." : "Nome como aparece para o cliente, código e quanto custa executar e cobrar."}</p>
        </header>
        <div className="fgrid g4">
          {cNome}
          {cCodigo}
          {produto ? cBarras : cComissao}
          {produto && (
            <>
              {cGrupo}
              {cUnidade}
              {cCompra}
              {cComissao}
              {cLocalizacao}
            </>
          )}
        </div>
        {!produto && (
          <div className="custo" style={{ marginTop: 14 }}>
            {verCustos && money("custo", "Valor de custo", "Custo de execução")}
            {money("valor_venda", "Valor de venda", "Por unidade: hora, visita, peça…")}
            {verCustos && custoFinal > 0 && parseNum(f.valor_venda) > 0 && (
              <div className="f">
                <span>Margem</span>
                <b className="num big">{n2((parseNum(f.valor_venda) / custoFinal - 1) * 100)}%</b>
              </div>
            )}
          </div>
        )}
        {cChaves}
      </section>
    </>
  );

  // ---------- VALORES (produto) ----------
  const secValores = (
    <>
      {produto && (
        <section className="fsec reveal" id="s-valores">
          <header>
            <h2>Valores</h2>
            {verCustos && (
              <>
                <p>Informe o custo; cada tabela de preço sugere o valor pela margem. Edite a margem ou o preço — um recalcula o outro.</p>
                <button className="btn ghost hbtn" type="button" onClick={aplicarSugeridas}>
                  Aplicar margens sugeridas
                </button>
              </>
            )}
          </header>
          {verCustos && (
            <div className="custo">
              {money("custo", "Valor de custo")}
              <span className="op">+</span>
              {money("despesas_acessorias", "Despesas acessórias")}
              <span className="op">+</span>
              {money("outras_despesas", "Outras despesas")}
              <span className="op">=</span>
              <div className="f">
                <span>Custo final</span>
                <b className="num big" data-testid="custo-final">
                  {brl(custoFinal)}
                </b>
              </div>
            </div>
          )}
          <div className="table-wrap" style={{ marginTop: 14 }}>
            <table aria-label="Valores" className="precos cartoes-cel">
              <thead>
                <tr>
                  <th>Tabela de preço</th>
                  {verCustos && (
                    <>
                      <th className="r">Margem sugerida</th>
                      <th className="r">Preço sugerido</th>
                      <th className="r" style={{ width: 150 }}>
                        Margem usada
                      </th>
                    </>
                  )}
                  <th className="r" style={{ width: 170 }}>
                    Preço de venda
                  </th>
                </tr>
              </thead>
              <tbody>
                {tabelasVisiveis.length === 0 && (
                  <tr>
                    <td colSpan={verCustos ? 5 : 2} className="muted">
                      Nenhuma tabela de preço nas lojas selecionadas.
                    </td>
                  </tr>
                )}
                {tabelasVisiveis.map((t) => {
                  const p = precoDe(t);
                  return (
                    <tr key={t.id}>
                      <td className="nome">
                        {t.nome} {t.padrao && <span className="status s-ok">Padrão</span>}
                      </td>
                      {verCustos && (
                        <>
                          <td className="r num sug" data-label="Margem sugerida">{semSugestao(t) ? "—" : `${n2(t.lucro_pct)}%`}</td>
                          <td className="r num sug" data-label="Preço sugerido">{semSugestao(t) ? "—" : brl(custoFinal * (1 + parseNum(t.lucro_pct) / 100))}</td>
                          <td className="r" data-label="Margem usada">
                            <input className="cell num" inputMode="decimal" value={p.lucro} disabled={travada(t)} onChange={(e) => mudarLucro(t.id, e.target.value)} aria-label={`Margem ${t.nome}`} />
                          </td>
                        </>
                      )}
                      <td className="r" data-label="Preço de venda">
                        <input className="cell num" inputMode="decimal" value={p.valor} placeholder={t.preco_da_loja ? "Preço padrão" : undefined} disabled={travada(t)} title={travada(t) ? "Tabela de loja a que você não tem acesso" : undefined} onChange={(e) => mudarValor(t.id, e.target.value)} onBlur={(e) => e.target.value && mudarValor(t.id, unitario(e.target.value, casasValores))} aria-label={`Preço ${t.nome}`} data-testid={`preco-${t.nome}`} />
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </>
  );

  // ---------- ESTOQUE ----------
  const secEstoque = (
    <>
      {produto && (
        <section className="fsec reveal" id="s-estoque">
          <header>
            <h2>Estoque por loja</h2>
            <p>{f.possui_variacoes ? "Limites para os alertas de reposição. O saldo fica em cada variação (seção Variações)." : "Limites para os alertas de reposição e o saldo atual de cada loja."}</p>
          </header>
          <div className="table-wrap">
            <table aria-label="Estoque por loja" className="cartoes-cel">
              <thead>
                <tr>
                  <th>Loja</th>
                  <th className="r">Mínimo</th>
                  <th className="r">Máximo</th>
                  {!f.possui_variacoes && <th className="r">{id ? "Saldo atual" : "Saldo inicial"}</th>}
                </tr>
              </thead>
              <tbody>
                {(lojas.data ?? [])
                  .filter((l) => f.lojas[l.id])
                  .map((l) => (
                    <tr key={l.id}>
                      <td className="nome">{l.nome}</td>
                      {(["minimo", "maximo", ...(f.possui_variacoes ? [] : ["atual"])] as (keyof LojaSel)[]).map((k) => (
                        <td className="r" key={k} data-label={k === "minimo" ? "Mínimo" : k === "maximo" ? "Máximo" : id ? "Saldo atual" : "Saldo inicial"}>
                          <input className="cell num" inputMode="decimal" value={f.lojas[l.id][k]} onChange={(e) => set("lojas", { ...f.lojas, [l.id]: { ...f.lojas[l.id], [k]: e.target.value } })} aria-label={`${k} ${l.nome}`} />
                        </td>
                      ))}
                    </tr>
                  ))}
              </tbody>
            </table>
          </div>
        </section>
      )}
    </>
  );

  // ---------- EMBALAGENS E CÓDIGOS DE BARRAS (OE-10) ----------
  const secEmbalagens = (
    <>
      {produto && id && !f.possui_variacoes && (
        <SecaoEmbalagens
          itemId={id}
          unidadeSigla={siglaVenda}
          codigoBarras={f.codigo_barras}
          precoUnidade={parseNum(precoDe(tabelasVisiveis.find((t) => t.padrao) ?? tabelasVisiveis[0] ?? ({ id: "" } as never)).valor) || parseNum(f.valor_venda) || 0}
          podeEditar={can("itens.produtos.editar")}
          ocupado={salvando || alterando}
          alterar={alterar}
          versao={versao}
          aoMudarCompra={(r) => {
            if (!r.atualizado_em) return;
            setVersao(r.atualizado_em);
            setF((x) => ({ ...x, fator_compra: brQ(r.fator_compra) || "1", unidade_compra_id: r.unidade_compra_id ?? "" }));
          }}
        />
      )}
    </>
  );

  // ---------- ALTERNATIVOS (ALT-01) ----------
  const secAlternativos = (
    <>
      {produto && id && !f.possui_variacoes && <Suspense fallback={null}><SecaoAlternativos itemId={id} podeEditar={can("itens.produtos.editar")} ocupado={salvando || alterando} /></Suspense>}
    </>
  );

  // ---------- TAGS (TAG-01): as variações herdam as tags do produto ----------
  const secTags = (
    <>
      {produto && id && (
        <section className="fsec reveal" id="s-tags">
          <header>
            <h2>Tags</h2>
            <p>Marcadores livres para filtrar a lista de produtos e os relatórios. As variações herdam as tags do produto.</p>
          </header>
          <TagsProduto id={id} />
        </section>
      )}
    </>
  );

  // ---------- LOTE E VALIDADE (OE-26) ----------
  const secLote = (
    <>
      {produto && (
        <section className="fsec reveal" id="s-lote">
          <header>
            <h2>Lote e validade</h2>
            <p>Opcional por produto. Cada entrada passa a pedir lote e validade; a venda sai pelo lote que vence primeiro. O estoque total do produto continua o mesmo: o lote só o detalha.</p>
          </header>
          {f.possui_variacoes ? (
            <p className="lote-vazio">Produto com variações ainda não controla lote.</p>
          ) : (
            <>
              <div className="lote-config">
                <div className="toggles">
                  <label>
                    <Switch checked={f.controle_lote.ativo} onChange={(v) => set("controle_lote", { ...f.controle_lote, ativo: v })} label="Controlar lote e validade" />
                    Controlar lote e validade
                  </label>
                </div>
                {f.controle_lote.ativo && (
                  <>
                    <Field label="Avisar antes do vencimento" error={err("controle_lote.alerta_dias")} hint="Aparece em Estoque › Lotes com a indicação «Próximo do vencimento».">
                      <div className="dias">
                        <Input kind="inteiro" inputMode="numeric" value={f.controle_lote.alerta_dias} onChange={(e) => set("controle_lote", { ...f.controle_lote, alerta_dias: e.target.value })} aria-label="Dias de aviso antes do vencimento" />
                        dias
                      </div>
                    </Field>
                    <Field label="Saída padrão" error={err("controle_lote.saida")}>
                      <Select
                        value={f.controle_lote.saida}
                        onChange={(e) => set("controle_lote", { ...f.controle_lote, saida: e.target.value as "fefo" })}
                        options={[
                          { value: "fefo", label: "FEFO: vence primeiro, sai primeiro" },
                          { value: "fifo", label: "FIFO: primeiro recebido, primeiro a sair" },
                        ]}
                        aria-label="Saída padrão"
                      />
                    </Field>
                    <Field label="Lote vencido" error={err("controle_lote.vencido")}>
                      <Select
                        value={f.controle_lote.vencido}
                        onChange={(e) => set("controle_lote", { ...f.controle_lote, vencido: e.target.value as "bloquear" })}
                        options={[
                          { value: "bloquear", label: "Bloquear a venda" },
                          { value: "avisar", label: "Só avisar" },
                        ]}
                        aria-label="Lote vencido"
                      />
                    </Field>
                    <div className="toggles">
                      <label>
                        <Switch checked={f.controle_lote.validade_obrigatoria} onChange={(v) => set("controle_lote", { ...f.controle_lote, validade_obrigatoria: v })} label="Validade obrigatória na entrada" />
                        Validade obrigatória na entrada (sem validade, a entrada não é salva)
                      </label>
                    </div>
                  </>
                )}
              </div>
              {err("controle_lote.ativo") && <small className="err">{err("controle_lote.ativo")}</small>}
              {id && existente.data?.controle_lote?.ativo && (
                <div className="lote-bloco">
                  <h3>Saldo por lote{me.data?.loja_atual?.nome ? ` · ${me.data.loja_atual.nome}` : ""}</h3>
                  <SaldoPorLote itemId={id} lojaNome={me.data?.loja_atual?.nome} unidade={siglaVenda} />
                </div>
              )}
            </>
          )}
        </section>
      )}
    </>
  );

  // ---------- VARIAÇÕES ----------
  const secVariacoes = (
    <>
      {produto && (
        <section className="fsec" id="s-var">
          <header>
            <h2>Variações</h2>
            <p>Ative “Tem variações” para gerar uma combinação por grade — cada uma com código, código de barras, preço e estoque próprios.</p>
          </header>
          {!f.possui_variacoes ? (
            <div className="muted small">
              Este produto não tem variações.{" "}
              <button type="button" className="btn ghost" onClick={() => set("possui_variacoes", true)}>
                Ativar variações
              </button>
            </div>
          ) : (
            <>
              {(grades.data ?? []).length === 0 ? (
                <p className="muted">
                  Cadastre as grades (cor, tamanho, sabor…) em <Link to="/itens/auxiliares">Grupos, unidades e grades</Link>.
                </p>
              ) : (
                <div className="fgrid g4">
                  {(grades.data ?? []).map((g) => (
                    <div key={g.id} className="f">
                      <span>{g.nome}</span>
                      <div className="grades">
                        {g.valores.map((v) => {
                          const on = (gradesSel[g.id] ?? []).includes(v);
                          return (
                            <button type="button" key={v} className={`chip ${on ? "on" : ""}`} onClick={() => setGradesSel((s) => ({ ...s, [g.id]: on ? (s[g.id] ?? []).filter((x) => x !== v) : [...(s[g.id] ?? []), v] }))}>
                              {v}
                            </button>
                          );
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              )}
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8, marginTop: 10 }}>
                <button type="button" className="btn" onClick={gerarCombinacoes} disabled={!Object.values(gradesSel).some((v) => v.length)}>
                  Gerar combinações
                </button>
                <button type="button" className="btn ghost" onClick={() => set("variacoes", [...f.variacoes, { chave: novoId(), variacao: "", codigo: "", codigo_barras: "", valor: "", estoque: {} }])}>
                  <Plus className="ic" />
                  Variação manual
                </button>
              </div>
              {err("variacoes") && <small className="err">{err("variacoes")}</small>}
              {f.variacoes.length > 0 && (
                <div className="table-wrap" style={{ marginTop: 10 }}>
                  <table aria-label="Variações" className="cartoes-cel">
                    <thead>
                      <tr>
                        <th>Variação</th>
                        <th>Código</th>
                        <th>Código de barras</th>
                        <th className="r">Preço padrão</th>
                        {lojasSel.map((l) => (
                          <th className="r" key={l}>
                            Estoque {lojasSel.length > 1 ? lojas.data?.find((x) => x.id === l)?.nome : ""}
                          </th>
                        ))}
                        <ThAcoes rotulo="Remover" />
                      </tr>
                    </thead>
                    <tbody>
                      {f.variacoes.map((v, i) => (
                        <tr key={v.chave}>
                          <td className="nome" data-label="Variação">
                            <div className="fv-linha">
                              {fotoDaVariacao(v)}
                              <div className="fv-nome">
                                <input className="cell" style={{ width: 160, textAlign: "left" }} value={v.variacao} onChange={(e) => setVar(i, { variacao: e.target.value })} aria-label={`Variação ${i + 1}`} />
                                {err(`variacoes[${i}].variacao`) && <small className="err">{err(`variacoes[${i}].variacao`)}</small>}
                              </div>
                            </div>
                          </td>
                          <td data-label="Código">
                            <input className="cell mono" style={{ textAlign: "left" }} value={v.codigo} placeholder="automático" onChange={(e) => setVar(i, { codigo: e.target.value })} aria-label="Código da variação" />
                          </td>
                          <td data-label="Código de barras">
                            <input className="cell mono" style={{ width: 140, textAlign: "left" }} value={v.codigo_barras} onChange={(e) => setVar(i, { codigo_barras: e.target.value })} aria-label="Código de barras da variação" />
                          </td>
                          <td className="r" data-label="Preço padrão">
                            <input className="cell num" value={v.valor} placeholder="igual" onChange={(e) => setVar(i, { valor: e.target.value })} aria-label="Preço da variação" />
                          </td>
                          {lojasSel.map((l) => (
                            <td className="r" key={l} data-label={`Estoque ${lojasSel.length > 1 ? lojas.data?.find((x) => x.id === l)?.nome : ""}`.trim()}>
                              <input className="cell num" style={{ width: 80 }} value={v.estoque[l] ?? ""} onChange={(e) => setVar(i, { estoque: { ...v.estoque, [l]: e.target.value } })} aria-label="Estoque da variação" />
                            </td>
                          ))}
                          <td>
                            <button type="button" className="icon-btn" aria-label="Remover variação" onClick={() => set("variacoes", f.variacoes.filter((_, j) => j !== i))}>
                              <Trash className="ic" />
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}
        </section>
      )}
    </>
  );

  // ---------- COMPOSIÇÃO ----------
  const secComposicao = (
    <>
      {produto && f.possui_composicao && (
        <section className="fsec" id="s-kit">
          <header>
            <h2>Composição do kit</h2>
            <p>Itens que formam este produto. Selecione o estoque usado nas próximas vendas.</p>
          </header>
          <Field label="Estoque do kit"><select value={f.estoque_proprio_kit ? "kit" : "componentes"} onChange={e=>set("estoque_proprio_kit",e.target.value==="kit")}><option value="componentes">Baixar componentes</option><option value="kit">Baixar o próprio kit</option></select></Field>
          <BuscaSelect
            label="Adicionar componente"
            placeholder="Buscar produto pelo nome ou código"
            buscar={(t) => api.call(api.client.GET("/itens/sugestoes", { params: { query: { q: t, limite: 8 } } })).then((r) => r.filter((x) => x.tipo === "produto" && x.id !== id))}
            exato={(x, q) => x.codigo_barras === q || x.codigo === q}
            render={(x) => (
              <CelulaProduto foto={x.foto_id}>
                {x.nome}
                <small>
                  {x.codigo} · {brl(x.valor)}
                </small>
              </CelulaProduto>
            )}
            onPick={(x) => !f.componentes.some((c) => c.item_id === x.id) && set("componentes", [...f.componentes, { item_id: x.id, nome: x.nome, quantidade: "1", foto_id: x.foto_id }])}
          />
          {err("componentes") && <small className="err">{err("componentes")}</small>}
          <ul className="lp-lista" style={{ marginTop: 10 }}>
            {f.componentes.map((c, i) => (
              <LinhaProduto
                key={c.item_id}
                data-testid="kit-componente"
                foto={c.foto_id}
                nome={c.nome}
                colunas={[{ titulo: "Quantidade", valor: <input className="cell num" style={{ width: 100 }} value={c.quantidade} onChange={(e) => set("componentes", f.componentes.map((x, j) => (j === i ? { ...x, quantidade: e.target.value } : x)))} aria-label={`Quantidade de ${c.nome}`} /> }]}
                controle={
                  <button type="button" className="icon-btn" aria-label="Remover" onClick={() => set("componentes", f.componentes.filter((_, j) => j !== i))}>
                    <X className="ic" />
                  </button>
                }
              />
            ))}
          </ul>
        </section>
      )}
    </>
  );

  // ---------- FISCAL ----------
  const secFiscal = (
    <>
      {produto ? (
        <section className="fsec" id="s-fiscal">
          <header>
            <h2>Fiscal</h2>
            <p>Usado na NF-e e NFC-e. Regras do produto têm prioridade sobre as do grupo e do NCM.</p>
          </header>
          <div className="fgrid g4">
            <Field como="div" label="NCM" span={2} error={err("ncm")} hint={f.ncm_desc || (f.ncm ? undefined : "Busque pelo código ou pela descrição")}>
              {f.ncm ? (
                <div className="inbtn">
                  <Input className="mono" value={f.ncm} onChange={(e) => set("ncm", e.target.value)} aria-label="NCM" />
                  <button type="button" className="btn" onClick={() => setF((x) => ({ ...x, ncm: "", ncm_desc: "" }))}>
                    Alterar
                  </button>
                </div>
              ) : (
                <BuscaSelect
                  label="NCM"
                  {...buscaNCM}
                  onPick={(n) => setF((x) => ({ ...x, ncm: n.codigo, ncm_desc: n.descricao }))}
                />
              )}
            </Field>
            <Field label="CEST" error={err("cest")} como="div">
              <CampoCEST ncm={f.ncm} onEscolher={(c) => set("cest", c)}>
                <Input className="mono" value={f.cest} onChange={(e) => set("cest", e.target.value)} placeholder="7 números" aria-label="CEST" />
              </CampoCEST>
            </Field>
            <Field label="Origem" error={err("origem")}>
              <Select value={f.origem} onChange={(e) => set("origem", e.target.value)} placeholder="Não informada" options={ORIGENS.map((o, i) => ({ value: String(i), label: o }))} />
            </Field>
            <Field label="Cód. benefício fiscal" error={err("cod_beneficio")}>
              <Input value={f.cod_beneficio} onChange={(e) => set("cod_beneficio", e.target.value)} />
            </Field>
            <Field label="FCI" error={err("fci")} hint="Ficha de conteúdo de importação">
              <Input value={f.fci} onChange={(e) => set("fci", e.target.value)} />
            </Field>
            <Field label="Produto específico">
              <Select
                value={f.produto_especifico}
                onChange={(e) => set("produto_especifico", e.target.value)}
                options={[
                  { value: "nao", label: "Não" },
                  { value: "medicamento", label: "Medicamento" },
                  { value: "veiculo", label: "Veículo" },
                  { value: "arma", label: "Arma" },
                  { value: "combustivel", label: "Combustível" },
                ]}
              />
            </Field>
          </div>
          <h3 style={{ margin: "18px 0 8px", fontSize: 13.5 }}>Regras fiscais do produto</h3>
          <RegrasFiscais nome="Regras fiscais do produto" regras={f.regras_fiscais} onChange={(r) => set("regras_fiscais", r)} erros={erros} />
          <div className="regra-prio">
            <span className={f.regras_fiscais.length ? "on" : ""}>Produto</span>
            <CaretRight className="ic sm" />
            <span className={!f.regras_fiscais.length && grupoAtual?.regras_fiscais.length ? "on" : ""}>Grupo</span>
            <CaretRight className="ic sm" />
            <span className={!f.regras_fiscais.length && !grupoAtual?.regras_fiscais.length ? "on" : ""}>NCM</span>
            <small className="muted">
              {f.regras_fiscais.length ? "Aplica-se a regra deste produto." : grupoAtual?.regras_fiscais.length ? `Usa a regra do grupo ${grupoAtual.nome}.` : "Sem regra própria: aplica-se a tributação do NCM."}
            </small>
          </div>
        </section>
      ) : (
        <section className="fsec" id="s-fiscal">
          <header>
            <h2>Fiscal (NFS-e)</h2>
            <p>Atividade, códigos e alíquotas usados na nota de serviço.</p>
          </header>
          <div className="fgrid g4">
            {(
              [
                ["atividade", "Atividade de serviço", 2],
                ["codigo_servico", "Código do serviço (LC 116)"],
                ["codigo_tributacao", "Código de tributação municipal"],
                ["nbs", "Código NBS"],
                ["cnae", "CNAE"],
                ["descricao_atividade", "Descrição da atividade", 2],
              ] as [keyof Schemas["FiscalServico"], string, 2?][]
            ).map(([k, l, span]) => (
              <Field key={k} label={l} span={span}>
                <Input value={(f.fiscal_servico[k] as string) ?? ""} onChange={(e) => set("fiscal_servico", { ...f.fiscal_servico, [k]: e.target.value })} />
              </Field>
            ))}
          </div>
          <h3 style={{ margin: "18px 0 8px", fontSize: 13.5 }}>Alíquotas (%)</h3>
          <div className="fgrid g4" style={{ gridTemplateColumns: "repeat(6, minmax(0,1fr))" }}>
            {(["iss", "cofins", "pis", "csll", "ir", "inss"] as const).map((k) => (
              <Field key={k} label={k.toUpperCase()} hint={k === "cofins" || k === "pis" ? "Apenas até 2026" : undefined}>
                <Input kind="decimal" className="num" inputMode="decimal" value={f.fiscal_servico[k] ?? ""} onChange={(e) => set("fiscal_servico", { ...f.fiscal_servico, [k]: e.target.value })} />
              </Field>
            ))}
          </div>
          <div className="toggles">
            <label>
              <Switch checked={!!f.fiscal_servico.descontar_impostos} onChange={(v) => set("fiscal_servico", { ...f.fiscal_servico, descontar_impostos: v })} label="Descontar impostos" />
              Descontar impostos do valor total
            </label>
            <label>
              <Switch checked={!!f.fiscal_servico.descontar_deducoes} onChange={(v) => set("fiscal_servico", { ...f.fiscal_servico, descontar_deducoes: v })} label="Descontar deduções" />
              Descontar deduções no valor total
            </label>
          </div>
        </section>
      )}
    </>
  );

  // ---------- DETALHES ----------
  const secDetalhes = (
    <>
      <section className="fsec" id="s-det">
        <header>
          <h2>Detalhes</h2>
          <p>{produto ? "Pesos e medidas (frete e nota), campos extras e descrição." : "Campos extras (duração, garantia…) e descrição para orçamentos e notas."}</p>
        </header>
        <div className="fgrid g4">
          {produto &&
            (
              [
                ["peso_bruto", "Peso bruto (kg)"],
                ["peso_liquido", "Peso líquido (kg)"],
                ["largura", "Largura (cm)"],
                ["altura", "Altura (cm)"],
                ["comprimento", "Comprimento (cm)"],
              ] as const
            ).map(([k, l]) => (
              <Field key={k} label={l} error={err(k)}>
                <Input kind="decimal" className="num" inputMode="decimal" value={f[k]} onChange={(e) => set(k, e.target.value)} />
              </Field>
            ))}
          {(extras.data ?? []).map((c) => {
            const v = f.campos_extras[c.id] as string | number | undefined;
            const on = (val: string) => set("campos_extras", { ...f.campos_extras, [c.id]: val });
            return (
              <Field key={c.id} label={c.nome} req={c.obrigatorio} error={err(`campos_extras.${c.id}`)}>
                {c.tipo === "lista" ? (
                  <Select value={String(v ?? "")} onChange={(e) => on(e.target.value)} placeholder="Selecione" options={c.opcoes.map((o) => ({ value: o, label: o }))} />
                ) : c.tipo === "numero" ? (
                  <EntradaNumeroExtra valor={v} onChange={on} />
                ) : (
                  <Input type={c.tipo === "data" ? "date" : "text"} value={String(v ?? "")} onChange={(e) => on(e.target.value)} />
                )}
              </Field>
            );
          })}
        </div>
        <Field label="Descrição" className="s4">
          <textarea rows={3} value={f.descricao} onChange={(e) => set("descricao", e.target.value)} placeholder={produto ? "Aparece na loja virtual e nos orçamentos" : "Incluído nos orçamentos e notas"} />
        </Field>
        {produto && (
          <div className="fgrid g4">
            <Field label="Garantia (meses)" className="s2" hint="Prazo concedido ao cliente; impresso na venda. Vazio = sem garantia.">
              <Input kind="inteiro" inputMode="numeric" maxLength={3} value={f.garantia_meses} onChange={(e) => set("garantia_meses", e.target.value)} placeholder="Ex.: 12" data-testid="garantia-meses" />
            </Field>
            <Field label="Garantia do fornecedor (meses)" className="s2" hint="Apenas informativa; não é impressa na venda.">
              <Input kind="inteiro" inputMode="numeric" maxLength={3} value={f.garantia_fornecedor_meses} onChange={(e) => set("garantia_fornecedor_meses", e.target.value)} data-testid="garantia-fornecedor-meses" />
            </Field>
          </div>
        )}
        <Field label="Aviso na venda" className="s4" hint="Aparece ao adicionar o item a um orçamento ou venda. Apenas avisa, sem bloquear.">
          <textarea rows={2} maxLength={300} value={f.aviso_venda} onChange={(e) => set("aviso_venda", e.target.value)} placeholder="Ex.: produto descontinuado, confirmar estoque" aria-label="Aviso na venda" />
        </Field>
      </section>
    </>
  );

  // ---------- FOTOS ----------
  const secFotos = (
    <>
      <section className="fsec" id="s-fotos">
        <header>
          <h2>Fotos</h2>
          <p>Até 10 imagens de 5 MB. A primeira é a principal · {totalFotos} de 10.</p>
        </header>
        <div className="fotos">
          {fotos.map((ft, i) => (
            <FotoSalva
              key={ft.id}
              id={ft.id}
              principal={i === 0}
              onPrincipal={i > 0 ? () => ordenarFotos([ft.id, ...fotos.filter((x) => x.id !== ft.id).map((x) => x.id)]) : undefined}
              onEsquerda={i > 0 ? () => ordenarFotos(fotos.map((x, j) => (j === i - 1 ? ft.id : j === i ? fotos[i - 1].id : x.id))) : undefined}
              onDireita={i < fotos.length - 1 ? () => ordenarFotos(fotos.map((x, j) => (j === i + 1 ? ft.id : j === i ? fotos[i + 1].id : x.id))) : undefined}
              onExcluir={() => excluirFoto(ft.id)}
            />
          ))}
          {fotosNovas.map((file, i) => (
            <div key={i} className={`foto ${fotos.length === 0 && i === 0 ? "principal" : ""}`}>
              <FotoNova file={file} />
              {fotos.length === 0 && i === 0 && <span>Principal</span>}
              <div className="acts">
                <button type="button" aria-label="Remover foto" onClick={() => setFotosNovas((x) => x.filter((_, j) => j !== i))}>
                  <X className="ic sm" />
                </button>
              </div>
            </div>
          ))}
          {totalFotos < 10 && (
            <label className="foto add">
              <Plus className="ic" />
              <span>Adicionar</span>
              <input type="file" accept="image/*" multiple hidden onChange={(e) => (enviarFotos(Array.from(e.target.files ?? [])), (e.target.value = ""))} data-testid="fotos" />
            </label>
          )}
        </div>
      </section>
    </>
  );

  // ---------- FORNECEDORES E LOJAS ----------
  const secFornecedores = (
    <>
      <section className="fsec" id="s-forn">
        <header>
          <h2>Fornecedores e lojas</h2>
          <p>{produto ? "Quem fornece (agiliza compras) e em quais lojas o produto é vendido." : "Quem presta ou fornece o serviço e em quais lojas ele aparece."}</p>
        </header>
        <div style={{ maxWidth: 420 }}>
          <BuscaSelect
            label="Adicionar fornecedor"
            placeholder="Buscar fornecedor pelo nome ou CNPJ"
            buscar={buscarFornecedores}
            render={(p) => (
              <>
                {p.nome}
                <small>{p.documento_formatado}</small>
              </>
            )}
            onPick={(p) => !f.fornecedores.some((x) => x.fornecedor_id === p.id) && set("fornecedores", [...f.fornecedores, { fornecedor_id: p.id, nome: p.nome, codigo_no_fornecedor: "", prazo_dias: "", qtd_minima: "", preco: "" }])}
          />
        </div>
        {err("fornecedores") && <small className="err">{err("fornecedores")}</small>}
        {f.fornecedores.length > 0 && (
          <ul className="mini-list lista-fornecedores" style={{ marginTop: 10, maxWidth: 620 }}>
            {f.fornecedores.map((x, i) => (
              <li key={x.fornecedor_id}>
                <span>{x.nome}</span>
                <input className="cell" style={{ width: "100%", textAlign: "left" }} placeholder="Código no fornecedor" value={x.codigo_no_fornecedor} onChange={(e) => set("fornecedores", f.fornecedores.map((y, j) => (j === i ? { ...y, codigo_no_fornecedor: e.target.value } : y)))} aria-label="Código no fornecedor" />
                <button type="button" className="icon-btn" aria-label="Remover fornecedor" onClick={() => set("fornecedores", f.fornecedores.filter((_, j) => j !== i))}>
                  <X className="ic" />
                </button>
                <div style={{ gridColumn: "1 / -1", display: "flex", flexWrap: "wrap", gap: 8 }}>
                  {([["prazo_dias", "Prazo (dias)", "numeric"], ["qtd_minima", "Pedido mínimo", "decimal"], ["preco", "Preço de compra", "decimal"]] as const).map(([campo, rotulo, modo]) => (
                    <input
                      key={campo}
                      className="cell"
                      style={{ flex: "1 1 120px", minWidth: 0, textAlign: "left" }}
                      inputMode={modo}
                      placeholder={campo === "preco" && !verCustos ? OCULTO : rotulo}
                      disabled={campo === "preco" && !verCustos}
                      value={x[campo]}
                      onChange={(e) => set("fornecedores", f.fornecedores.map((y, j) => (j === i ? { ...y, [campo]: e.target.value } : y)))}
                      aria-label={`${rotulo} — ${x.nome}`}
                      data-testid={`forn-${campo}-${i}`}
                    />
                  ))}
                </div>
              </li>
            ))}
          </ul>
        )}
        <div style={{ display: "flex", alignItems: "center", gap: 10, margin: "16px 0 8px" }}>
          <b style={{ fontSize: 13.5, fontWeight: 500 }}>Lojas</b>
          <span className="muted small">
            {lojasSel.length} de {lojas.data?.length ?? 0} selecionadas
          </span>
          {lojasSel.length < (lojas.data?.length ?? 0) && (
            <button type="button" className="btn ghost" onClick={() => set("lojas", Object.fromEntries((lojas.data ?? []).map((l) => [l.id, f.lojas[l.id] ?? { minimo: "", maximo: "", atual: "" }])))}>
              Selecionar todas
            </button>
          )}
        </div>
        <div className={`lojas ${err("lojas") ? "has-error" : ""}`}>
          {(lojas.data ?? []).map((l) => {
            const on = !!f.lojas[l.id];
            return (
              <label key={l.id} className={`loja-card ${on ? "on" : ""}`}>
                <Storefront className="ic" />
                <div>
                  <b>{l.nome}</b>
                  <small>{on ? "Disponível" : "Não disponível"}</small>
                </div>
                <input
                  type="checkbox"
                  checked={on}
                  onChange={(e) => {
                    const nx = { ...f.lojas };
                    if (e.target.checked) nx[l.id] = { minimo: "", maximo: "", atual: "" };
                    else delete nx[l.id];
                    set("lojas", nx);
                  }}
                />
              </label>
            );
          })}
        </div>
        {err("lojas") && <small className="err">{err("lojas")}</small>}
      </section>
    </>
  );

  const faixaDeApoio = <ErroApoio consultas={[[lojas, OQUE.lojas], [unidades, OQUE.unidades], [grupos, OQUE.grupos], [tabelas, OQUE.tabelas], [grades, OQUE.grades], [extras, OQUE.extras], [gerais, OQUE.casas]]} />;

  if (celular) {
    const tabPadrao = tabelasVisiveis.find((t) => t.padrao) ?? tabelasVisiveis[0];
    const precoPadrao = tabPadrao ? precoDe(tabPadrao).valor : "";
    const comErro = partesDosErros(erros);
    const margemDoServico = !produto && verCustos && custoFinal > 0 && parseNum(f.valor_venda) > 0 ? n2((parseNum(f.valor_venda) / custoFinal - 1) * 100) : null;
    const larga = (campo: ReactNode) => campo && <div className="larga">{campo}</div>;
    const inicio = produto ? (
      <>
        {larga(cNome)}
        {cCodigo}
        {cUnidade}
        {larga(cBarras)}
      </>
    ) : (
      <>
        {larga(cNome)}
        {larga(cCodigo)}
      </>
    );
    const fim = (
      <>
        <div className="itf-grade">
          {produto ? (
            <>
              {verCustos && money("custo", "Custo")}
              {tabPadrao && (
                <Field label="Preço de venda">
                  <div className="money">
                    <i>R$</i>
                    <Input className="num" inputMode="decimal" value={precoPadrao} placeholder={tabPadrao.preco_da_loja ? "Preço padrão" : undefined} disabled={travada(tabPadrao)} onChange={(e) => mudarValor(tabPadrao.id, e.target.value)} onBlur={(e) => e.target.value && mudarValor(tabPadrao.id, unitario(e.target.value, casasValores))} aria-label="Preço de venda" data-testid="preco-celular" />
                  </div>
                </Field>
              )}
              {verCustos && parseNum(precoPadrao) > 0 && parseNum(precoPadrao) < custoFinal && (
                <p className="itf-aviso-preco" role="status">Preço inferior ao custo</p>
              )}
              {larga(cGrupo)}
              {larga(cCompra)}
              {larga(cComissao)}
              {larga(cLocalizacao)}
            </>
          ) : (
            <>
              {larga(cComissao)}
              {verCustos && money("custo", "Valor de custo", "Custo de execução")}
              {money("valor_venda", "Valor de venda", "Por unidade: hora, visita, peça…")}
              {margemDoServico && <p className="itf-margem larga">Margem {margemDoServico}%</p>}
            </>
          )}
        </div>
        {cChaves}
      </>
    );
    const margem = verCustos && (
      <p className="itf-margem">
        Custo final <b className="num">{brl(custoFinal)}</b> · margem média <b className="num">{n2(margemMedia)}%</b>
      </p>
    );
    const todas: [string, string, ReactNode, boolean][] = [
      ["dados", "Dados gerais", null, true],
      ["precos", "Preços", <>{secValores}{margem}</>, produto],
      ["estoque", "Estoque", <>{secEstoque}{secEmbalagens}{secLote}</>, produto],
      ["impostos", "Impostos", secFiscal, true],
      ["variacoes", "Variações", secVariacoes, produto && f.possui_variacoes],
      ["composicao", "Composição", secComposicao, produto && f.possui_composicao],
      ["fotos", "Fotos", secFotos, true],
      ["detalhes", "Detalhes", <>{secDetalhes}{secTags}{secAlternativos}</>, true],
      ["fornecedores", "Fornecedores e lojas", secFornecedores, true],
    ];
    const partes = todas.filter((t) => t[3]).map(([pid, titulo, conteudo]) => ({ id: pid, titulo, conteudo, comErro: comErro.has(pid) }));
    return (
      <EstadoDaTela>
        <Suspense fallback={<Spinner />}>
          <ItemFormCelular
            nome={`item-form:${id ?? "novo"}`}
            titulo={id ? `Editar ${cfg.nome}` : `Novo ${cfg.nome}`}
            subtitulo={id ? existente.data?.nome : undefined}
            aoVoltar={() => void nav({ to: id ? `/itens/${rota}/${id}` : `/itens/${rota}` })}
            aoSalvarENovo={id ? undefined : () => salvar(true)}
            aoSalvar={() => salvar()}
            rotuloSalvar={`Salvar ${cfg.nome}`}
            salvando={salvando || alterando}
            atual={partes.some((p) => p.id === parte) ? parte : "dados"}
            aoMudarParte={setParte}
            partes={partes}
            foto={{ id: fotos[0]?.id, arquivo: fotos.length ? undefined : fotosNovas[0], podeEnviar: true, aoEnviar: enviarFotos, aoGerenciar: () => setParte("fotos") }}
            aoLerCodigo={produto ? (codigo) => set("codigo_barras", codigo) : undefined}
            dadosInicio={inicio}
            dadosFim={fim}
            aviso={faixaDeApoio}
            saida={saida}
          />
        </Suspense>
      </EstadoDaTela>
    );
  }

  return (
    <EstadoDaTela>
    <section className="view-form">
      {saida.node}
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">
            <Link to={id ? `/itens/${rota}/${id}` : `/itens/${rota}`} className="back">
              <ArrowLeft className="ic sm" /> {id ? existente.data?.nome : cfg.titulo}
            </Link>
          </div>
          <h1>{id ? `Editar ${cfg.nome}` : `Novo ${cfg.nome}`}</h1>
        </div>
      </div>

      {faixaDeApoio}
      <div className="form-layout">
        <nav className="form-nav reveal" aria-label="Seções">
          {secoes.map(([s, l, n]) => (
            <a key={s} {...linkSecao(s)} className={secao === s ? "on" : ""}>
              {l} {n !== undefined && <Num n={n} className="count" />}
            </a>
          ))}
        </nav>

        <div className="form-body">
          {secDados}
          {secValores}
          {secEstoque}
          {secEmbalagens}
          {secAlternativos}
          {secTags}
          {secLote}
          {secVariacoes}
          {secComposicao}
          {secFiscal}
          {secDetalhes}
          {secFotos}
          {secFornecedores}
        </div>
      </div>

      <div className="savebar">
        <span className="muted">
          {Object.keys(erros).length ? (
            <span style={{ color: "var(--danger)" }}>Confira os campos destacados</span>
          ) : produto && verCustos ? (
            <>
              Custo final <b className="num">{brl(custoFinal)}</b> · margem média <b className="num">{n2(margemMedia)}%</b>
            </>
          ) : id ? (
            `Editando ${existente.data?.codigo}`
          ) : (
            "Preencha e salve"
          )}
        </span>
        <div className="actions">
          <Link to={id ? `/itens/${rota}/${id}` : `/itens/${rota}`} className="btn ghost">
            Cancelar
          </Link>
          {!id && (
            <button className="btn" onClick={() => salvar(true)} disabled={salvando || alterando}>
              Salvar e novo
            </button>
          )}
          <button className="btn primary" onClick={() => salvar()} disabled={salvando || alterando} data-testid="salvar">
            {salvando ? "Salvando…" : `Salvar ${cfg.nome}`} <span className="kbd">Ctrl S</span>
          </button>
        </div>
      </div>
    </section>
    </EstadoDaTela>
  );
}

/** Prévia de uma foto ainda não enviada (a URL local vive no efeito, não no render). */
function FotoNova({ file }: { file: File }) {
  const url = useUrlLocal(file);
  return url ? <img src={url} alt="" /> : null;
}

function FotoSalva({ id, principal, onPrincipal, onEsquerda, onDireita, onExcluir }: { id: string; principal: boolean; onPrincipal?: () => void; onEsquerda?: () => void; onDireita?: () => void; onExcluir: () => void }) {
  const url = useImagem(id);
  return (
    <div className={`foto ${principal ? "principal" : ""}`}>
      {url ? <img src={url} alt="" /> : <Image className="ic" />}
      {principal && <span>Principal</span>}
      <div className="acts">
        {onEsquerda && (
          <button type="button" aria-label="Mover para a esquerda" onClick={onEsquerda}>
            <CaretLeft className="ic sm" />
          </button>
        )}
        {onPrincipal && (
          <button type="button" aria-label="Tornar principal" onClick={onPrincipal}>
            <Star className="ic sm" />
          </button>
        )}
        {onDireita && (
          <button type="button" aria-label="Mover para a direita" onClick={onDireita}>
            <CaretRight className="ic sm" />
          </button>
        )}
        <button type="button" aria-label="Excluir foto" onClick={onExcluir}>
          <Trash className="ic sm" />
        </button>
      </div>
    </div>
  );
}

/** Quem a API deixa listar os grupos de tributação e as naturezas de operação. */
const PERM_LISTAR_FISCAL = "fiscal.auxiliares.ver|fiscal.notas.ver|fiscal.notas.criar|fiscal.notas.editar";

/** As opções de um nome de cadastro fiscal: `null` = não dá para listar (sem permissão ou a consulta falhou), o campo fica de texto. */
function nomesFiscais(pode: boolean, q: { data?: { nome: string }[]; isError: boolean }) {
  if (!pode || (q.isError && !q.data)) return null;
  return { carregado: !!q.data, nomes: [...new Map((q.data ?? []).map((x) => [x.nome.toLowerCase(), x.nome])).values()] };
}

/**
 * Grupo de tributação ou natureza de uma regra fiscal: a nota procura pelo nome (sem diferenciar maiúsculas), então escolhe-se entre os
 * cadastrados. Um valor antigo digitado que não existe continua no campo, marcado, até a pessoa trocar.
 */
function CampoNomeFiscal({ rotulo, valor, lista, vazio, semCadastro, placeholder, onChange }: { rotulo: string; valor: string; lista: ReturnType<typeof nomesFiscais>; vazio: string; semCadastro: string; placeholder: string; onChange: (v: string) => void }) {
  if (!lista) return <input className="cell" style={{ width: "100%", textAlign: "left" }} value={valor} onChange={(e) => onChange(e.target.value)} aria-label={rotulo} placeholder={placeholder} />;
  const igual = lista.nomes.find((n) => n.toLowerCase() === valor.trim().toLowerCase());
  const opcoes = lista.nomes.map((n) => ({ value: n === igual ? valor : n, label: n }));
  if (valor && !igual) opcoes.unshift({ value: valor, label: lista.carregado ? `${valor} (não cadastrado)` : valor });
  return (
    <>
      <Select style={{ width: "100%" }} aria-label={rotulo} value={valor} onChange={(e) => onChange(e.target.value)} placeholder={vazio} options={opcoes} />
      {valor && !igual && lista.carregado && <small style={{ display: "block", color: "var(--warning)", whiteSpace: "normal" }}>{semCadastro}</small>}
    </>
  );
}

/** Tabela de regras fiscais (produto e grupo). */
export function RegrasFiscais({ nome, regras, onChange, erros = {} }: { /** A11Y-27: o nome da tabela para o leitor de tela («Regras fiscais do grupo», «Regras fiscais do produto») */ nome: string; regras: Schemas["RegraFiscal"][]; onChange: (r: Schemas["RegraFiscal"][]) => void; erros?: Record<string, string> }) {
  const idsRegras = useLinhasComId();
  const can = useCan();
  const podeListar = can(PERM_LISTAR_FISCAL);
  const grupos = useGruposTrib({ enabled: podeListar });
  const naturezas = useNaturezas(undefined, { enabled: podeListar });
  const listaGrupos = nomesFiscais(podeListar, grupos);
  const listaNaturezas = nomesFiscais(podeListar, naturezas);
  const setR = (i: number, k: keyof Schemas["RegraFiscal"], v: string) => onChange(regras.map((r, j) => (j === i ? { ...r, [k]: v } : r)));
  return (
    <>
      {regras.length > 0 && <ErroApoio consultas={[[grupos, OQUE.gruposTrib], [naturezas, OQUE.naturezasOperacao]]} />}
      {regras.length > 0 && (
        <div className="table-wrap">
          <table aria-label={nome} className="cartoes-cel cartoes-tab regras-fiscais">
            <thead>
              <tr>
                <th>Grupo de tributação</th>
                <th>Natureza de operação</th>
                <th>CFOP interno</th>
                <th>CFOP interestadual</th>
                <ThAcoes style={{ width: 40 }} rotulo="Remover" />
              </tr>
            </thead>
            <tbody>
              {regras.map((r, i) => (
                <tr key={idsRegras.chave(i)}>
                  <td className="nome" data-label="Grupo de tributação">
                    <CampoNomeFiscal rotulo="Grupo de tributação" valor={r.grupo_tributacao} lista={listaGrupos} vazio="Selecione" placeholder="Ex.: Substituição tributária" semCadastro="Este grupo não existe: os impostos seguem a natureza de operação." onChange={(v) => setR(i, "grupo_tributacao", v)} />
                    {erros[`regras_fiscais[${i}].grupo_tributacao`] && <small className="err">{erros[`regras_fiscais[${i}].grupo_tributacao`]}</small>}
                  </td>
                  <td data-label="Natureza de operação">
                    <CampoNomeFiscal rotulo="Natureza de operação" valor={r.natureza ?? ""} lista={listaNaturezas} vazio="Todas" placeholder="Todas" semCadastro="Esta natureza não existe: a regra não se aplica a nenhuma nota." onChange={(v) => setR(i, "natureza", v)} />
                  </td>
                  <td data-label="CFOP interno">
                    <CampoCFOP titulo={`Buscar CFOP na tabela (regra ${i + 1}, operação interna)`} onEscolher={(c) => setR(i, "cfop_interno", c)}>
                      <input className="cell mono" style={{ textAlign: "left" }} value={r.cfop_interno ?? ""} onChange={(e) => setR(i, "cfop_interno", e.target.value)} aria-label="CFOP interno" placeholder="5102" />
                    </CampoCFOP>
                  </td>
                  <td data-label="CFOP interestadual">
                    <CampoCFOP titulo={`Buscar CFOP na tabela (regra ${i + 1}, operação interestadual)`} onEscolher={(c) => setR(i, "cfop_interestadual", c)}>
                      <input className="cell mono" style={{ textAlign: "left" }} value={r.cfop_interestadual ?? ""} onChange={(e) => setR(i, "cfop_interestadual", e.target.value)} aria-label="CFOP interestadual" placeholder="6102" />
                    </CampoCFOP>
                  </td>
                  <td>
                    <button type="button" className="icon-btn" aria-label="Remover regra" onClick={() => onChange(idsRegras.remover(regras, i))}>
                      <Trash className="ic" />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <button type="button" className="btn ghost" style={{ marginTop: 8 }} onClick={() => onChange([...regras, { grupo_tributacao: "" }])}>
        <Plus className="ic" />
        Adicionar regra fiscal
      </button>
    </>
  );
}

