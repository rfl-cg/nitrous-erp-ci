import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErro, msgErroSimples, msgCampos, errosDeCampos } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import "./embalagens.css";
import { Etiqueta, Impressao, PAGINAS, type Dados } from "./etiquetaImpressao";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Printer, Question, Trash, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, type SetStateAction } from "react";
import { EstadoDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { brl, dataBR, contagem } from "../../lib/format";
import { capitalizar } from "../../lib/datas";
import { acaoConflitoDeEdicao, useEditorVersionado, registroAtualizado } from "../../lib/versao-edicao";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, InputInteiro, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { ItensTabs, MolduraItens, useTabelas } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { emCss } from "../../lib/tamanho-tela";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { qtd, virgula } from "../../lib/numeros";
import { InputDecimal } from "../../ui/InputDecimal";
import { ajustarCampos } from "./etiquetas-campos";
import { useConfigGerais } from "../../lib/gerais";
import { CampoBusca } from "../../ui/CampoBusca";
import { DestaqueNaLista } from "../../ui/Sugestao";

type Config = Schemas["ConfigEtiqueta"];
type Campo = Schemas["CampoEtiqueta"];


/** UX-23: teto de etiquetas por produto e por impressão (decisão tomada no lugar do Rafael, em PENDENCIAS.md, «Decisões recentes»). */
const MAX_ETIQUETAS_POR_PRODUTO = 999;
const MAX_ETIQUETAS = 5000;

/** Medidas comuns de etiquetas (as margens centralizam na folha). */
const PADROES: { id: string; nome: string; pagina: "a4" | "carta" | "bobina"; l: number; a: number; col: number; lin: number; gapH?: number; gapV?: number }[] = [
  { id: "a4-3x7", nome: "A4 · 21 por folha (63,5 × 38,1 mm)", pagina: "a4", l: 63.5, a: 38.1, col: 3, lin: 7, gapH: 2.5 },
  { id: "a4-3x8", nome: "A4 · 24 por folha (63,5 × 33,9 mm)", pagina: "a4", l: 63.5, a: 33.9, col: 3, lin: 8, gapH: 2.5 },
  { id: "a4-4x10", nome: "A4 · 40 por folha (48,5 × 25,4 mm)", pagina: "a4", l: 48.5, a: 25.4, col: 4, lin: 10 },
  { id: "a4-5x13", nome: "A4 · 65 por folha (38,1 × 21,2 mm)", pagina: "a4", l: 38.1, a: 21.2, col: 5, lin: 13 },
  { id: "carta-3x10", nome: "Carta · 30 por folha (66,7 × 25,4 mm)", pagina: "carta", l: 66.7, a: 25.4, col: 3, lin: 10, gapH: 3.1 },
  { id: "bobina-40x25", nome: "Bobina · 40 × 25 mm", pagina: "bobina", l: 40, a: 25, col: 1, lin: 1 },
  { id: "bobina-2x33x22", nome: "Bobina 2 colunas · 33 × 22 mm", pagina: "bobina", l: 33, a: 22, col: 2, lin: 1, gapH: 2 },
];

/** No celular a lista de produtos vira cartões; código de barras e data ficam no fim do cartão. */
const COLUNAS_ETIQUETAS: ColunaResponsiva[] = [
  { id: "qtd", label: "Qnt.", prioridade: 1 },
  { id: "codigo", label: "Código", prioridade: 2 },
  { id: "barras", label: "Código de barras", prioridade: 3 },
  { id: "nome", label: "Nome", prioridade: 1, principal: true },
  { id: "valor", label: "Valor", prioridade: 1 },
  { id: "estoque", label: "Estoque", prioridade: 2 },
  { id: "criado", label: "Cadastrado em", prioridade: 3 },
];
const COLUNAS_MODELOS: ColunaResponsiva[] = [
  { id: "nome", label: "Nome", prioridade: 1 },
  { id: "papel", label: "Papel", prioridade: 1 },
  { id: "etiqueta", label: "Etiqueta", prioridade: 2 },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

function aplicarPadrao(c: Config, id: string): Config {
  const p = PADROES.find((x) => x.id === id);
  if (!p) return { ...c, padrao: id };
  const gapH = p.gapH ?? 0;
  const gapV = p.gapV ?? 0;
  const [W, H] = p.pagina === "bobina" ? [p.col * p.l + (p.col - 1) * gapH + 4, p.a] : PAGINAS[p.pagina];
  const r1 = (n: number) => Math.round(n * 10) / 10;
  return {
    ...c,
    padrao: id,
    pagina: p.pagina,
    largura_mm: p.l,
    altura_mm: p.a,
    colunas: p.col,
    linhas: p.lin,
    passo_horizontal_mm: r1(p.l + gapH),
    passo_vertical_mm: r1(p.a + gapV),
    margem_lateral_mm: r1(Math.max(0, (W - (p.col * p.l + (p.col - 1) * gapH)) / 2)),
    margem_superior_mm: r1(p.pagina === "bobina" ? 0 : Math.max(0, (H - (p.lin * p.a + (p.lin - 1) * gapV)) / 2)),
    campos: ajustarCampos(c.campos, p.l, p.a),
  };
}

const novoModelo = (): { nome: string; config: Config } => ({
  nome: "",
  config: aplicarPadrao({ padrao: "", altura_mm: 25, largura_mm: 40, pagina: "a4", colunas: 1, linhas: 1, margem_superior_mm: 0, margem_lateral_mm: 0, passo_horizontal_mm: 0, passo_vertical_mm: 0, fonte: "helvetica", fonte_pt: 8, campos: [] }, "a4-3x8"),
});

const NOMES_CAMPO: Record<string, string> = { nome: "Nome do produto", codigo: "Código interno", codigo_barras: "Código de barras", valor: "Valor", lote: "Lote (só ao imprimir de Estoque › Lotes)", validade: "Validade (só ao imprimir de Estoque › Lotes)", preco_promocional: "Preço promocional (só com tabela de preço menor que a padrão)", preco_de: "Preço “de” riscado (valor da tabela padrão)", descricao: "Descrição no topo", texto: "Texto fixo", localizacao: "Localização no estoque" };

const EXEMPLO: Dados = { nome: "Água mineral com gás 500 ml", codigo: "2000000000015", codigo_barras: "7896000000019", valor: "2.50", localizacao: "A-03" };


const GerarEtiquetasCelular = lazy(() => import("./celular/GerarEtiquetasCelular"));
const CabecaItensCel = lazy(() => import("./celular/TelaItensCel").then((m) => ({ default: m.CabecaItensCel })));

export function Etiquetas() {
  const [aba, setAba] = useState<"gerar" | "modelos">("gerar");
  const [ajuda, setAjuda] = useState(false);
  const celular = useModoUI() === "celular";
  const abas = (
    <Tabs
      className={celular ? "cel-partes" : "reveal"}
      value={aba}
      onChange={setAba}
      items={[
        { value: "gerar", label: "Gerar etiquetas" },
        { value: "modelos", label: "Modelos" },
      ]}
    />
  );
  return (
    <>
      {!celular && (
        <div className="page-head reveal">
          <div>
            <div className="eyebrow">Cadastros</div>
            <h1>Etiquetas de produtos</h1>
          </div>
          <div className="actions">
            <button className="btn ghost" onClick={() => setAjuda(true)}>
              <Question className="ic" />
              Funcionamento
            </button>
          </div>
        </div>
      )}
      {!celular && <ItensTabs />}
      {!celular && abas}
      {/* a mesma posição nas duas vistas: o modelo em edição sobrevive ao aparelho girado; no celular, «Gerar» traz a própria tela */}
      <MolduraItens
        celular={celular && aba === "modelos"}
        cabeca={
          <Suspense fallback={null}>
            <CabecaItensCel titulo="Etiquetas de produtos" abas={abas} acoes={[{ rotulo: "Funcionamento", icone: Question, abre: "dialog", aoTocar: () => setAjuda(true) }]} />
          </Suspense>
        }
      >
        <div style={celular ? undefined : { marginTop: 16 }}>
          {aba === "modelos" ? (
            <Modelos />
          ) : (
            <EstadoDaTela>
              {celular ? (
                <Suspense fallback={<Spinner />}>
                  <GerarEtiquetasCelular abas={abas} irModelos={() => setAba("modelos")} aoAjuda={() => setAjuda(true)} />
                </Suspense>
              ) : (
                <Gerar irModelos={() => setAba("modelos")} />
              )}
            </EstadoDaTela>
          )}
        </div>
      </MolduraItens>
      <Modal open={ajuda} onClose={() => setAjuda(false)} title="Funcionamento das etiquetas">
        <ol className="how" style={{ margin: 0 }}>
          <li>
            <b>Modelo:</b> as medidas do seu papel (um padrão comum ou altura, largura, margens e colunas) e onde cada informação aparece.
          </li>
          <li>
            <b>Conteúdo impresso:</b> nome, código, preço da tabela selecionada e código de barras (EAN-13 ou Code 128).
          </li>
          <li>
            <b>Imprimir:</b> filtre os produtos, informe a quantidade de cada um e clique em Imprimir. Na janela de impressão, use escala 100% e margens “Nenhuma”.
          </li>
        </ol>
      </Modal>
    </>
  );
}

// ---------- Gerar ----------
export function useGerarEtiquetas() {
  const podeImp = usePodeImprimir()("itens.produtos");
  const toast = useToast();
  // erro-silencioso: o erro aparece nas vistas, em AvisosDasEtiquetas
  const tabelas = useTabelas();
  // erro-silencioso: o erro aparece nas vistas, em AvisosDasEtiquetas
  const modelos = useQuery({ queryKey: ["modelos-etiqueta"], queryFn: () => api.call(api.client.GET("/modelos-etiqueta")) });
  const idsUrl = useMemo(() => new URLSearchParams(location.search).get("ids") ?? "", []);
  const [ids, setIds] = useEstadoDaTela("eti-ids", idsUrl);
  const [q, setQ] = useEstadoDaTela("eti-q", "");
  const qq = useDebouncedValor(q, 250);
  // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  // volta à 1 junto com a busca atrasada; mantida no estado da tela, para o aparelho girado não perder a página
  const [page, setPage] = usePaginaQueReinicia(qq, useEstadoDaTela("eti-pagina", { busca: qq, page: 1 }));
  const [tabela, setTabela] = useEstadoDaTela("eti-tabela", "");
  const [modeloId, setModeloId] = useEstadoDaTela("eti-modelo", "");
  const [qtds, setQtds] = useEstadoDaTela<Record<string, number>>("eti-qtds", {});
  /** OE-10: qual código imprimir por produto (a embalagem escolhida; vazio = o código da unidade) */
  const [embSel, setEmbSel] = useEstadoDaTela<Record<string, string>>("eti-emb", {});
  const [cache, setCache] = useEstadoDaTela<Record<string, Schemas["EtiquetaItem"]>>("eti-cache", {});
  const [imprimindo, setImprimindo] = useEstadoDaTela<{ cfg: Config; itens: Dados[] } | null>("eti-imprimindo", null);
  // erro-silencioso: o erro aparece nas vistas, em AvisosDasEtiquetas
  const lista = useQuery({
    queryKey: ["etiquetas", qq, page, tabela, ids],
    queryFn: () => api.call(api.client.GET("/etiquetas/itens", { params: { query: { q: qq || undefined, page, per_page: 50, tabela_id: tabela || undefined, ids: ids || undefined } } })),
    placeholderData: keepPreviousData,
  });
  // itens vindos da lista (?ids=) já começam marcados com 1 etiqueta
  useEffect(() => {
    if (!lista.data) return;
    setCache((c) => ({ ...c, ...Object.fromEntries(lista.data.items.map((i) => [i.id, i])) }));
    if (ids && idsUrl === ids) setQtds((x) => (Object.keys(x).length ? x : Object.fromEntries(lista.data.items.map((i) => [i.id, 1]))));
  }, [lista.data, ids, idsUrl, setCache, setQtds]);
  const modelo = modelos.data?.find((m) => m.id === modeloId) ?? modelos.data?.[0];
  const total = Object.values(qtds).reduce((s, n) => s + (n || 0), 0);
  const imprimir = () => {
    if (!modelo) return toast("Crie um modelo de etiqueta primeiro.", "erro");
    if (total > MAX_ETIQUETAS) return toast("No máximo 5.000 etiquetas por impressão. Divida em partes.", "erro");
    const itens: Dados[] = [];
    for (const [id, n] of Object.entries(qtds)) {
      const it = cache[id];
      const e = it?.embalagens?.find((x) => x.id === embSel[id]);
      if (it) for (let i = 0; i < n; i++) itens.push({ nome: e ? `${it.nome} (${e.sigla})` : it.nome, codigo: it.codigo, codigo_barras: e ? e.codigo_barras : it.codigo_barras, valor: e ? e.valor : it.valor, localizacao: it.localizacao });
    }
    if (!itens.length) return toast("Informe a quantidade de etiquetas de pelo menos um produto.", "erro");
    setImprimindo({ cfg: modelo.config, itens });
  };
  return { podeImp, tabelas, modelos, ids, setIds, q, setQ, qq, page, setPage, tabela, setTabela, setModeloId, qtds, setQtds, embSel, setEmbSel, lista, modelo, total, imprimir, imprimindo, setImprimindo };
}

type Geracao = ReturnType<typeof useGerarEtiquetas>;

/** Os campos de cima (busca, tabela e modelo), iguais nas duas vistas. */
export function FiltrosEtiquetas({ st }: { st: Geracao }) {
  const { q, setQ, ids, setIds, tabela, setTabela, tabelas, modelo, modelos, setModeloId } = st;
  return (
    <>
      <CampoBusca
        valor={q} aoMudar={(v) => (setQ(v), setIds(""))} rotulo="Buscar produtos" placeholder="Nome, código ou código de barras"
      />
      {ids && (
        <button className="chip on" onClick={() => setIds("")}>
          Produtos selecionados na lista <X className="ic" />
        </button>
      )}
      <Select value={tabela} onChange={(e) => setTabela(e.target.value)} aria-label="Tabela de preço" placeholder="Tabela padrão" options={(tabelas.data ?? []).filter((t) => !t.padrao).map((t) => ({ value: t.id, label: t.nome }))} className="mini" />
      <Select value={modelo?.id ?? ""} onChange={(e) => setModeloId(e.target.value)} aria-label="Modelo de etiqueta" options={(modelos.data ?? []).map((m) => ({ value: m.id, label: m.nome }))} placeholder={modelos.data?.length ? undefined : "Sem modelos"} className="mini" />
    </>
  );
}

type ItemEtiqueta = Schemas["EtiquetaItem"];

/** O que falta para imprimir: o erro das consultas de apoio e o primeiro modelo. */
export function AvisosDasEtiquetas({ st, irModelos }: { st: Geracao; irModelos: () => void }) {
  const { tabelas, modelos, lista } = st;
  return (
    <>
      <ErroApoio consultas={[[tabelas, OQUE.tabelas], [modelos, "os modelos de etiqueta"]]} />
      {estadoDaLista(modelos, !modelos.data?.length) === "vazio" && (
        <div className="fsec" style={{ marginBottom: 12 }}>
          <p style={{ margin: 0 }}>
            Você ainda não tem um modelo de etiqueta.{" "}
            <button className="btn ghost link-modelo" onClick={irModelos}>
              Criar modelo
            </button>
          </p>
        </div>
      )}
      <AvisoAtualizar q={lista} />
    </>
  );
}

export function QuantidadeDaEtiqueta({ st, item: i }: { st: Geracao; item: ItemEtiqueta }) {
  const { qtds, setQtds } = st;
  return <InputInteiro className="cell num" style={{ width: 64 }} min={0} max={MAX_ETIQUETAS_POR_PRODUTO} vazio={0} value={qtds[i.id]} placeholder="0" onChange={(n) => setQtds({ ...qtds, [i.id]: n ?? 0 })} aria-label={`Quantidade de etiquetas de ${i.nome}`} />;
}

/** O código que sai na etiqueta: o da embalagem escolhida ou o da unidade. */
export const codigoNaEtiqueta = (st: Geracao, i: ItemEtiqueta) => (st.embSel[i.id] ? i.embalagens.find((e) => e.id === st.embSel[i.id])?.codigo_barras : i.codigo_barras || "SEM GTIN");

export function EmbalagemDaEtiqueta({ st, item: i }: { st: Geracao; item: ItemEtiqueta }) {
  const { embSel, setEmbSel } = st;
  if (i.embalagens.length === 0) return null;
  return (
    <select className="var-sel emb-sel" value={embSel[i.id] ?? ""} onChange={(e) => setEmbSel({ ...embSel, [i.id]: e.target.value })} aria-label={`Código a imprimir de ${i.nome}`} data-testid="etiqueta-embalagem">
      <option value="">Unidade</option>
      {i.embalagens.map((e) => (
        <option key={e.id} value={e.id}>
          {e.nome} ({e.sigla} · {qtd(e.fator)} un.)
        </option>
      ))}
    </select>
  );
}

/** A paginação e a impressão em andamento. */
export function PeDasEtiquetas({ st }: { st: Geracao }) {
  const { page, setPage, lista, imprimindo, setImprimindo } = st;
  return (
    <>
      <RodapePaginacao pagina={page} total={lista.data?.total ?? 0} tamanho={50} paginar={setPage} nome="etiquetas possíveis" esconder="tudo" />
      {imprimindo && <Impressao cfg={imprimindo.cfg} itens={imprimindo.itens} onFim={() => setImprimindo(null)} />}
    </>
  );
}

function Gerar({ irModelos }: { irModelos: () => void }) {
  const st = useGerarEtiquetas();
  const { podeImp, lista, total, imprimir, qtds, qq } = st;
  return (
    <>
      <div className="toolbar">
        <FiltrosEtiquetas st={st} />
        <div className="right documento-imprimir">
          {lista.isFetching && <Spinner />}
          {podeImp && (
            <button className="btn primary" onClick={imprimir} disabled={!total} data-testid="imprimir-etiquetas">
              <Printer className="ic" />
              Imprimir {total ? `${total} etiqueta${total > 1 ? "s" : ""}` : "etiquetas"}
            </button>
          )}
        </div>
      </div>
      <AvisosDasEtiquetas st={st} irModelos={irModelos} />
      <TabelaResponsiva rotulo="Gerar etiquetas" className="table-wrap" colunas={COLUNAS_ETIQUETAS} semCartoes={lista.isLoading || !lista.data?.items.length}>
        <table>
          <thead>
            <tr>
              <th style={{ width: 90 }}>Qnt.</th>
              <th>Código</th>
              <th>Código de barras</th>
              <th>Nome</th>
              <th className="r">Valor</th>
              <th className="r">Estoque</th>
              <th>Cadastrado em</th>
            </tr>
          </thead>
          <tbody>
            {(lista.data?.items ?? []).map((i) => (
              <tr key={i.id} className={qtds[i.id] ? "sel" : ""}>
                <td>
                  <QuantidadeDaEtiqueta st={st} item={i} />
                </td>
                <td className="mono muted"><DestaqueNaLista texto={i.codigo} q={qq} /></td>
                <td className="mono muted">
                  {codigoNaEtiqueta(st, i)}
                  <EmbalagemDaEtiqueta st={st} item={i} />
                </td>
                <td><CelulaProduto foto={i.foto_id}><DestaqueNaLista texto={i.nome} q={qq} /></CelulaProduto></td>
                <td className="r num">{brl(i.valor)}</td>
                <td className="r num">{qtd(i.estoque)}</td>
                <td className="num muted">{dataBR(i.criado_em)}</td>
              </tr>
            ))}
            {estadoDaLista(lista, !lista.data?.items.length) === "erro" && (
              <tr>
                <td colSpan={7}>
                  <ErroCarregar q={lista} oque="os produtos" />
                </td>
              </tr>
            )}
            {estadoDaLista(lista, !lista.data?.items.length) === "vazio" && (
              <tr>
                <td colSpan={7}>
                  <Empty title="Nenhum produto encontrado" />
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </TabelaResponsiva>
      <PeDasEtiquetas st={st} />
    </>
  );
}

// ---------- Modelos ----------
type RascunhoModelo = { id?: string; nome: string; config: Config; versao?: string };

function modeloParaEditor(modelo: Schemas["ModeloEtiqueta"]): RascunhoModelo {
  return { id: modelo.id, nome: modelo.nome, config: modelo.config, versao: modelo.atualizado_em };
}

export function Modelos() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const modelos = useQuery({ queryKey: ["modelos-etiqueta"], queryFn: () => api.call(api.client.GET("/modelos-etiqueta")) });
  const { edit, setEdit, alterar } = useEditorVersionado(modelos.data, modeloParaEditor);
  if (edit) {
    const recarregar = async () => {
      const registro = await registroAtualizado(modelos, edit.id);
      if (registro === undefined) return;
      setEdit(registro ? modeloParaEditor(registro) : null);
    };
    return <EditorModelo rascunho={edit} alterar={alterar} recarregar={recarregar} onFim={() => setEdit(null)} />;
  }
  return (
    <div className="fsec">
      <header>
        <h2>Modelos de etiqueta</h2>
        <p>Medidas do papel e conteúdo de cada etiqueta. O modelo é selecionado na impressão.</p>
        {can("itens.auxiliares.criar") && (
          <button className="btn hbtn" onClick={() => setEdit(novoModelo())} data-testid="novo-modelo">
            <Plus className="ic" />
            Novo modelo
          </button>
        )}
      </header>
      <AvisoAtualizar q={modelos} />
      <CorpoDaLista
        q={modelos}
        oque="os modelos de etiqueta"
        vazio={!modelos.data?.length ? <Empty title="Nenhum modelo" text="Selecione um padrão de papel (A4, carta ou bobina) ou informe as medidas, e posicione nome, preço e código de barras." /> : null}
      >
        <TabelaResponsiva rotulo="Modelos de etiqueta" semEnvoltorioDesktop colunas={COLUNAS_MODELOS}><table>
          <thead>
            <tr>
              <th>Nome</th>
              <th>Papel</th>
              <th>Etiqueta</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(modelos.data ?? []).map((m) => (
              <tr key={m.id}>
                <td>{m.nome}</td>
                <td className="muted">
                  {m.config.pagina === "bobina" ? "Bobina" : m.config.pagina.toUpperCase()} · {m.config.colunas * m.config.linhas} por {m.config.pagina === "bobina" ? "linha" : "folha"}
                </td>
                <td className="muted num">
                  {virgula(String(m.config.largura_mm))} × {virgula(String(m.config.altura_mm))} mm
                </td>
                <td className="r">
                  {can("itens.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${m.nome}`} onClick={() => setEdit(modeloParaEditor(m))}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("itens.auxiliares.excluir") && (
                    <button
                      className="icon-btn rm"
                      aria-label={`Excluir ${m.nome}`}
                      onClick={async () => {
                        if (!(await confirm(`Excluir o modelo “${m.nome}”?`, "O modelo deixa de aparecer na impressão.", "Excluir", true))) return;
                        try {
                          await api.call(api.client.DELETE("/modelos-etiqueta/{id}", { params: { path: { id: m.id } } }));
                          qc.invalidateQueries({ queryKey: ["modelos-etiqueta"] });
                        } catch (e) {
                          toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
                        }
                      }}
                    >
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      {node}
    </div>
  );
}

function EditorModelo({ rascunho, alterar, recarregar, onFim }: {
  rascunho: RascunhoModelo;
  alterar: (valor: SetStateAction<RascunhoModelo | null>) => void;
  recarregar: () => Promise<void>;
  onFim: () => void;
}) {
  const qc = useQueryClient();
  const toast = useToast();
  const { id, nome, config: c, versao } = rascunho;
  const setC = (valor: SetStateAction<Config>) => alterar((atual) =>
    atual && { ...atual, config: typeof valor === "function" ? valor(atual.config) : valor },
  );
  const localizar = !!useConfigGerais().data?.localizacao_estoque;
  const [sel, setSel] = useState(0);
  const [erros, setErros] = useState<Record<string, string>>({});
  const area = useRef<HTMLDivElement>(null);
  const envoltoria = useRef<HTMLDivElement>(null);
  const [larguraMax, setLarguraMax] = useState(320);
  useLayoutEffect(() => {
    const el = envoltoria.current;
    if (!el) return;
    const medir = () => {
      const w = Math.floor(el.clientWidth);
      if (w > 0) setLarguraMax(Math.min(320, Math.max(160, w)));
    };
    medir();
    const ro = new ResizeObserver(medir);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const escala = Math.min(8, larguraMax / c.largura_mm, 220 / c.altura_mm);
  const set = <K extends keyof Config>(k: K, v: Config[K]) => setC((x) => ({ ...x, [k]: v, padrao: k === "campos" || k === "fonte" || k === "fonte_pt" || k === "descricao_topo" || k === "limite_caracteres" ? x.padrao : "personalizado" }));
  // `inteiro`: colunas e linhas (int na API) usam o campo de inteiro; as medidas e o tamanho da fonte (double) o decimal. Vazio vale 0, como antes.
  const num = (k: keyof Config, label: string, inteiro = false) => (
    <Field label={label} req error={erros[`config.${k}`]}>
      {inteiro
        ? <InputInteiro className="num" min={0} vazio={0} value={Number(c[k]) || 0} onChange={(n) => set(k, (n ?? 0) as never)} />
        : <InputDecimal className="num" value={Number(c[k]) || 0} onChange={(n) => set(k, (n ?? 0) as never)} />}
    </Field>
  );
  const setCampo = (i: number, patch: Partial<Campo>) => set("campos", c.campos.map((k, j) => (j === i ? { ...k, ...patch } : k)));
  // Arrasto de um campo no desenho. Segue o modelo de `painel/edicao/arrastar.ts`: o ponteiro fica capturado pelo próprio campo e os ouvintes
  // moram nele, presos a um `AbortController`. No toque o navegador pode tomar o gesto e mandar `pointercancel` (sem `pointerup`): o arrasto
  // termina ali e o campo fica onde estava. Sair da tela no meio do gesto também solta tudo.
  const arrasto = useRef<AbortController | null>(null);
  useEffect(() => () => arrasto.current?.abort(), []);
  const arrastar = (i: number, e: React.PointerEvent<HTMLElement>) => {
    e.preventDefault();
    setSel(i);
    arrasto.current?.abort();
    const alvo = e.currentTarget;
    const id = e.pointerId;
    const ctl = new AbortController();
    arrasto.current = ctl;
    alvo.setPointerCapture(id);
    const k = c.campos[i];
    const x0 = e.clientX;
    const y0 = e.clientY;
    const fim = (ev: PointerEvent) => {
      if (ev.pointerId !== id) return;
      ctl.abort();
      if (arrasto.current === ctl) arrasto.current = null;
      try { alvo.releasePointerCapture(id); } catch { /* melhor-esforço: já solto */ }
    };
    const mv = (ev: PointerEvent) => {
      if (ev.pointerId !== id) return;
      const r1 = (n: number) => Math.round(n * 2) / 2;
      // `setC` funcional: parte do estado mais novo, para o arrasto não desfazer o que o painel mudou durante o gesto.
      setC((atual) => ({
        ...atual,
        campos: atual.campos.map((q, j) => j !== i ? q : {
          ...q,
          x: r1(Math.min(Math.max(0, k.x + emCss(ev.clientX - x0) / escala), atual.largura_mm - q.largura)),
          y: r1(Math.min(Math.max(0, k.y + emCss(ev.clientY - y0) / escala), atual.altura_mm - q.altura)),
        }),
      }));
    };
    const opc = { signal: ctl.signal };
    alvo.addEventListener("pointermove", mv, opc);
    alvo.addEventListener("pointerup", fim, opc);
    alvo.addEventListener("pointercancel", fim, opc);
    alvo.addEventListener("lostpointercapture", fim, opc);
  };
  const salvar = async () => {
    setErros({});
    try {
      if (id) await api.call(api.client.PUT("/modelos-etiqueta/{id}", { params: { path: { id } }, body: { nome, config: c, versao } }));
      else await api.call(api.client.POST("/modelos-etiqueta", { body: { nome, config: c } }));
      qc.invalidateQueries({ queryKey: ["modelos-etiqueta"] });
      toast("Modelo salvo");
      onFim();
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e, async () => {
          await recarregar();
          setSel(0);
        });
        if (acao) toast(e.message, "erro", acao);
        else {
          setErros(errosDeCampos(e, "nome"));
          toast(msgCampos(e), "erro");
        }
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const k = c.campos[sel];
  const [W, H] = c.pagina === "bobina" ? [c.margem_lateral_mm * 2 + c.passo_horizontal_mm * (c.colunas - 1) + c.largura_mm, c.margem_superior_mm + c.passo_vertical_mm * (c.linhas - 1) + c.altura_mm] : PAGINAS[c.pagina];
  const ef = Math.min(240 / W, 340 / H);
  return (
    <div className="eti-grid">
      <div>
        <div className="fsec">
          <header>
            <h2>{id ? "Editar modelo" : "Novo modelo"}</h2>
            <p>Selecione um padrão para preencher as medidas ou informe as do seu papel (em milímetros).</p>
          </header>
          <div className="fgrid g4">
            <Field label="Nome do modelo" req span={2} error={erros.nome}>
              <Input value={nome} onChange={(e) => alterar({ ...rascunho, nome: e.target.value })} placeholder="Gôndola 3 colunas" autoFocus data-testid="nome-modelo" />
            </Field>
            <Field label="Padrão da etiqueta" span={2}>
              <Select value={c.padrao} onChange={(e) => setC(aplicarPadrao(c, e.target.value))} options={[{ value: "personalizado", label: "Personalizado" }, ...PADROES.map((p) => ({ value: p.id, label: p.nome }))]} />
            </Field>
            <Field label="Papel">
              <Select
                value={c.pagina}
                onChange={(e) => set("pagina", e.target.value as never)}
                options={[
                  { value: "a4", label: "A4 (21,0 × 29,7 cm)" },
                  { value: "carta", label: "Carta (21,6 × 27,9 cm)" },
                  { value: "bobina", label: "Bobina / rolo" },
                ]}
              />
            </Field>
            {num("largura_mm", "Largura (mm)")}
            {num("altura_mm", "Altura (mm)")}
            {num("colunas", "Colunas", true)}
            {num("linhas", c.pagina === "bobina" ? "Linhas por página" : "Linhas na folha", true)}
            {num("margem_superior_mm", "Margem superior (mm)")}
            {num("margem_lateral_mm", "Margem lateral (mm)")}
            {num("passo_horizontal_mm", "Densidade horizontal (mm)")}
            {num("passo_vertical_mm", "Densidade vertical (mm)")}
          </div>
        </div>
        <div className="fsec" style={{ marginTop: 16 }}>
          <header>
            <h2>Personalize a etiqueta</h2>
            <p>Arraste os campos dentro da etiqueta. Clique num campo para ajustar posição, tamanho e fonte.</p>
          </header>
          <div className="fgrid g4" style={{ marginBottom: 12 }}>
            <Field label="Fonte">
              <Select
                value={c.fonte}
                onChange={(e) => set("fonte", e.target.value as never)}
                options={[
                  { value: "helvetica", label: "Helvetica" },
                  { value: "courier", label: "Courier" },
                  { value: "times", label: "Times" },
                ]}
              />
            </Field>
            {num("fonte_pt", "Tamanho da fonte (pt)")}
            <Field label="Limite de caracteres do nome" hint="0 = sem limite">
              <InputInteiro className="num" min={0} vazio={0} value={c.limite_caracteres ?? 0} onChange={(n) => set("limite_caracteres", n ?? 0)} />
            </Field>
            <Field label="Descrição no topo" hint="Texto fixo (campo “Descrição”)">
              <Input value={c.descricao_topo ?? ""} onChange={(e) => set("descricao_topo", e.target.value)} />
            </Field>
          </div>
          <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 12 }}>
            {Object.entries(NOMES_CAMPO).filter(([id]) => id !== "localizacao" || localizar).map(([id, label]) => (
              <button
                key={id}
                type="button"
                className="chip"
                onClick={() => {
                  set("campos", [...c.campos, { campo: id as Campo["campo"], x: 1, y: 1, largura: Math.min(c.largura_mm - 2, 30), altura: id === "codigo_barras" ? Math.min(c.altura_mm - 2, 12) : 5, texto: id === "texto" ? "Texto" : undefined }]);
                  setSel(c.campos.length);
                }}
              >
                <Plus className="ic" />
                {label}
              </button>
            ))}
          </div>
          <div ref={envoltoria}>
            <div className="eti-edit" ref={area} style={{ width: c.largura_mm * escala, height: c.altura_mm * escala }}>
              <Etiqueta cfg={c} dados={EXEMPLO} escala={escala} sel={sel} onPointerDown={arrastar} />
            </div>
          </div>
          {erros["config.campos"] && <small className="err">{erros["config.campos"]}</small>}
          {Object.entries(erros)
            .filter(([kk]) => kk.startsWith("config.campos["))
            .map(([kk, v]) => (
              <small key={kk} className="err" style={{ display: "block" }}>
                {v}
              </small>
            ))}
        </div>
      </div>
      <aside>
        <div className="fsec">
          <header>
            <h2>Folha</h2>
            <p>
              {contagem(c.colunas * c.linhas, "etiqueta", "etiquetas")} por {c.pagina === "bobina" ? "linha" : "folha"}
            </p>
          </header>
          <div className="eti-folha" style={{ width: W * ef, height: H * ef }}>
            {Array.from({ length: Math.min(c.colunas * c.linhas, 200) }).map((_, i) => (
              <div
                key={i}
                className="eti-cel"
                style={{
                  left: (c.margem_lateral_mm + (i % c.colunas) * Math.max(c.passo_horizontal_mm, c.largura_mm)) * ef,
                  top: (c.margem_superior_mm + Math.floor(i / c.colunas) * Math.max(c.passo_vertical_mm, c.altura_mm)) * ef,
                  width: c.largura_mm * ef,
                  height: c.altura_mm * ef,
                }}
              />
            ))}
          </div>
          {(erros["config.colunas"] || erros["config.linhas"]) && <small className="err">{erros["config.colunas"] || erros["config.linhas"]}</small>}
        </div>
        {k && (
          <div className="fsec" style={{ marginTop: 16 }}>
            <header>
              <h2>Propriedades do campo</h2>
              <p>{NOMES_CAMPO[k.campo]}</p>
            </header>
            <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
              {(["x", "y", "largura", "altura"] as const).map((p) => (
                <Field key={p} label={`${p === "x" ? "X" : p === "y" ? "Y" : capitalizar(p)} (mm)`}>
                  <InputDecimal className="num" value={k[p]} onChange={(n) => setCampo(sel, { [p]: n ?? 0 })} />
                </Field>
              ))}
              {k.campo !== "codigo_barras" && (
                <>
                  <Field label="Tamanho (pt)">
                    <InputDecimal className="num" value={k.fonte_pt} placeholder={String(c.fonte_pt)} onChange={(n) => setCampo(sel, { fonte_pt: n || undefined })} />
                  </Field>
                  <Field label="Alinhamento">
                    <Select
                      value={k.alinhamento ?? "esquerda"}
                      onChange={(e) => setCampo(sel, { alinhamento: e.target.value as never })}
                      options={[
                        { value: "esquerda", label: "Esquerda" },
                        { value: "centro", label: "Centro" },
                        { value: "direita", label: "Direita" },
                      ]}
                    />
                  </Field>
                  {k.campo === "texto" && (
                    <Field label="Texto" className="s2">
                      <Input value={k.texto ?? ""} onChange={(e) => setCampo(sel, { texto: e.target.value })} />
                    </Field>
                  )}
                  <div className="toggles" style={{ gridColumn: "1 / -1", marginTop: 4 }}>
                    {(["negrito", "italico", "sublinhado"] as const).map((p) => (
                      <label key={p}>
                        <Switch checked={!!k[p]} onChange={(v) => setCampo(sel, { [p]: v })} label={p} />
                        {p === "italico" ? "Itálico" : capitalizar(p)}
                      </label>
                    ))}
                  </div>
                </>
              )}
            </div>
            <button type="button" className="btn ghost" style={{ marginTop: 10 }} onClick={() => (set("campos", c.campos.filter((_, j) => j !== sel)), setSel(0))}>
              <Trash className="ic" />
              Remover campo
            </button>
          </div>
        )}
        <div style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 16 }}>
          <button className="btn ghost" onClick={onFim}>
            Cancelar
          </button>
          <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-modelo">
            Salvar modelo
          </button>
        </div>
      </aside>
    </div>
  );
}
