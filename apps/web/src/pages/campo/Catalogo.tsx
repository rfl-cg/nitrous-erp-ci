import type { Schemas } from "@nitrous/api-client";
import { CaretDown, Eye, MagnifyingGlass, Plus, Storefront, X } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { lazy, memo, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { hojeISO } from "../../lib/datas";
import { msgErroLeitura } from "../../lib/erro";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { useMe } from "../../lib/session";
import { Empty, Spinner, useToast } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { trechos } from "./busca";
import { useBuscaPedida } from "./busca-externa";
import { consultarCatalogo, consultarCatalogoLocal, type ConsultaCampo } from "./catalogo-local";
import { precoPadrao, useCarrinho, type RegrasPromo } from "./carrinho";
import { PrecoProduto } from "./Promo";
import { useRegrasCampo } from "./regras";
import { CartaoRotaHoje } from "./CartaoRotaHoje";
import { FolhaProduto } from "./FolhaProduto";
import { ChipAlternativas } from "./ChipAlternativas";
import { AVISO_FORA_DO_CATALOGO, useAbrirAlternativa } from "./alternativas-campo";
import { saldoVendavel } from "./alternativas-regras";
import { FotoProduto } from "../../ui/FotoProduto";
import { Stepper } from "./Stepper";
import { parseNum, qtd as qtdTexto } from "../../lib/numeros";
import { ComMicrofone } from "../../ui/Microfone";

const CatalogoCelular = lazy(() => import("./celular/CatalogoCelular"));

type Item = Schemas["CampoItem"];
type GrupoCampo = Schemas["CampoGrupo"];

const TAMANHO = 40;
export const chaveGrupo = (g: GrupoCampo) => g.id ?? "sem";

/** Nome com o trecho que casou com a busca em destaque. */
export function Destaque({ texto, q }: { texto: string; q: string }) {
  return (
    <>
      {trechos(texto, q).map((p, i) => (p.achou ? <mark key={i} className="cp-hl">{p.t}</mark> : <span key={i}>{p.t}</span>))}
    </>
  );
}

export function Estoque({ i }: { i: Item }) {
  if (i.tipo === "servico") return null;
  const n = Number(i.estoque);
  if (n > 0 && saldoVendavel(i, hojeISO()) <= 0) return <span className="cp-stk no">Vencido</span>; // ALT-01b
  return n > 0 ? <span className="cp-stk">{`${qtdTexto(n)} ${i.unidade}`.trim()}</span> : <span className="cp-stk no">Sem estoque</span>;
}

type MudarQtd = ReturnType<typeof useCarrinho>["mudarQtd"];
type OnAlternativa = (alternativoId: string, codigo: string) => void;
export type LinhaProps = { i: Item; q: string; oculto?: boolean; qtd: number; carregado: boolean; mudarQtd: MudarQtd; onAbrir: (i: Item) => void; onAdicionar: (i: Item) => void; onAlternativa?: OnAlternativa; promos: RegrasPromo | undefined };

/**
 * Uma linha do catálogo. Fica em `memo` e recebe só a quantidade dela: com milhares de itens, somar um produto ao pedido
 * refaz apenas a linha dele, não a lista inteira (VC-12).
 */
const LinhaProduto = memo(function LinhaProduto({ i, q, oculto, qtd, carregado, mudarQtd, onAbrir, onAdicionar, onAlternativa, promos }: LinhaProps) {
  // ALT-01b: sem saldo para vender (lote vencido não conta) e com alternativo ligado; o produto com variações mostra o chip na folha
  const alternativas = !!onAlternativa && i.tipo !== "servico" && !i.possui_variacoes && !!i.alternativas?.length && saldoVendavel(i, hojeISO()) <= 0;
  return (
    <li className={`cp-prod${alternativas ? " com-alt" : ""}`} data-testid="campo-produto" data-item={i.id}>
      <button type="button" className="cp-prod-abre" onClick={() => onAbrir(i)} aria-label={`Abrir ${i.nome}`}>
        <FotoProduto id={i.foto_id} nome="" />
        <span className="cp-prod-tx">
          <b><Destaque texto={i.nome} q={q} />{oculto && <span className="cp-oculto" data-testid="campo-oculto">oculto p/ vendedor</span>}</b>
          <span className="cp-mt">
            <span className="mono"><Destaque texto={i.codigo} q={q} /></span>
            <Estoque i={i} />
            {i.possui_variacoes && <span>· {i.variacoes.length} {i.variacoes.length === 1 ? "variação" : "variações"}</span>}
            {q && i.grupo_nome && <span>· {i.grupo_nome}</span>}
          </span>
          <PrecoProduto item={i} preco={precoPadrao(i)} unidade={i.unidade} promos={promos} className="cp-pz num" />
        </span>
      </button>
      {i.possui_variacoes ? (
        <button type="button" className="cp-esc" onClick={() => onAbrir(i)} aria-label={`Selecionar variação de ${i.nome}`}>
          {qtd > 0 ? <b className="num">{qtdTexto(qtd)}</b> : "Selecionar"}
        </button>
      ) : qtd > 0 ? (
        <Stepper nome={i.nome} valor={qtd} onMenos={() => mudarQtd(i.id, "", qtd - 1)} onMais={() => mudarQtd(i.id, "", qtd + 1)} onDigitar={(n) => mudarQtd(i.id, "", n)} />
      ) : (
        <button type="button" className="cp-add" aria-label={`Adicionar ${i.nome}`} disabled={!carregado} onClick={() => onAdicionar(i)}>
          <Plus className="ic" />
        </button>
      )}
      {alternativas && <div className="cp-prod-alt"><ChipAlternativas itemId={i.id} quantidade={1} nome={i.nome} onVer={onAlternativa} /></div>}
    </li>
  );
});

/** `cliente`: catálogo para mostrar ao cliente (VC-10): o servidor segue a regra do vendedor e nunca manda o custo. */
export type Filtros = { q: string; comEstoque: boolean; como: boolean; cliente?: boolean };

export const consulta = (f: Filtros, extra: Pick<ConsultaCampo, "grupo_id" | "per_page" | "page">): ConsultaCampo => ({
  q: f.q || undefined,
  com_estoque: f.comEstoque || undefined,
  como_vendedor: f.como || undefined,
  para_cliente: f.cliente || undefined,
  ...extra,
});

/** Escopo do vendedor logado (`undefined` até a sessão carregar: as consultas do catálogo esperam por ele). */
export const useEscopo = (): Escopo | undefined => {
  const me = useMe().data;
  return me ? escopoDe(me) : undefined;
};
const escopoOuErro = (escopo: Escopo | undefined): Escopo => {
  if (!escopo) throw new Error("A sessão ainda não foi carregada.");
  return escopo;
};

/**
 * Consulta o catálogo com o aparelho na frente (VC-12): o servidor segue mandando preço e saldo frescos, mas enquanto ele não
 * responde (rede lenta, primeira tela) a lista sai do catálogo já baixado, sem esperar. Sem catálogo no aparelho, só o servidor.
 */
export function useCatalogo(chave: unknown[], escopo: Escopo | undefined, c: ConsultaCampo, enabled = true) {
  const servidor = useQuery({
    queryKey: chave,
    enabled: enabled && !!escopo,
    queryFn: () => consultarCatalogo(escopoOuErro(escopo), c),
    networkMode: "always", // sem sinal a consulta cai no catálogo do aparelho (IndexedDB)
    placeholderData: (anterior) => anterior,
  });
  // erro-silencioso: só adianta a lista com o catálogo do aparelho; se a leitura local falhar, a consulta ao servidor segue e o erro dela (`isError`, abaixo) é o que aparece
  const local = useQuery({
    queryKey: [...chave, "aparelho"],
    // «como vendedor» precisa dos grupos liberados, que o aparelho não tem (catalogo-local.ts); «para o cliente» o aparelho responde com a regra do vendedor aplicada aqui
    enabled: enabled && !!escopo && !servidor.data && !c.como_vendedor,
    queryFn: async () => (await consultarCatalogoLocal(escopoOuErro(escopo), c)) ?? null,
    staleTime: 0,
    gcTime: 0,
    networkMode: "always",
  });
  const data = servidor.data ?? local.data ?? undefined;
  // pendente só se nem o servidor nem o aparelho têm resposta (o aparelho ainda lendo conta como pendente)
  return { data, isPending: !data && (servidor.isPending || (local.isPending && local.fetchStatus !== "idle")), isError: !data && servidor.isError, refetch: servidor.refetch, antiga: servidor.isPlaceholderData };
}

/**
 * Itens de um grupo (ou da busca), com «Mostrar mais». Quem vê tudo também sabe quais o vendedor não veria.
 * Com `cartao` (apresentação ao cliente) cada item sai no cartão dado, em grade, e não há marca de «oculto».
 */
export function Itens({ grupo, f, visaoCompleta, onAbrir, onAdicionar, onAlternativa, cartao, Linha = LinhaProduto, aoCarregar }: { grupo?: string; f: Filtros; visaoCompleta: boolean; onAbrir: (i: Item) => void; onAdicionar: (i: Item) => void; onAlternativa?: OnAlternativa; cartao?: (i: Item) => React.ReactNode; /** A linha do catálogo no celular (CEL-05). */ Linha?: React.ComponentType<LinhaProps>; aoCarregar?: (itens: Item[], total: number) => React.ReactNode }) {
  const [paginas, setPaginas] = useState(1);
  const carrinho = useCarrinho();
  const { linhas, mudarQtd, carregado } = carrinho;
  const { promos } = useRegrasCampo(); // uma leitura para a lista toda; a linha em `memo` recebe a mesma referência
  // unidades de cada produto no pedido (somando as variações), uma passada só para a lista inteira
  const qtds = useMemo(() => {
    const m = new Map<string, number>();
    for (const l of linhas) m.set(l.pai_id ?? l.item_id, (m.get(l.pai_id ?? l.item_id) ?? 0) + (parseNum(l.quantidade) || 0));
    return m;
  }, [linhas]);
  const escopo = useEscopo();
  const per = Math.min(500, TAMANHO * paginas);
  const lista = useCatalogo(["campo", "catalogo", "itens", grupo ?? "busca", f.q, f.comEstoque, f.como, !!f.cliente, per], escopo, consulta(f, { grupo_id: grupo, per_page: per }));
  // o que o vendedor veria (a visão completa mostra tudo e marca o resto); só depois da lista, para não disputar a rede com ela
  const vendedor = useQuery({
    queryKey: ["campo", "catalogo", "itens-vendedor", grupo ?? "busca", f.q, f.comEstoque, per],
    enabled: visaoCompleta && !f.como && !f.cliente && !!lista.data,
    queryFn: () => consultarCatalogo(escopoOuErro(escopo), consulta({ ...f, como: true }, { grupo_id: grupo, per_page: per })),
    networkMode: "always",
  });
  const visiveis = useMemo(() => new Set((vendedor.data?.items ?? []).map((i) => i.id)), [vendedor.data]);
  if (lista.isPending) return <div className="cp-centro"><Spinner /></div>;
  if (lista.isError) return <Empty title="Não foi possível carregar" text="Confira a conexão e tente novamente." action={<button className="btn" onClick={() => void lista.refetch()}>Tentar novamente</button>} />;
  if (!lista.data) return null;
  const itens = lista.data.items;
  if (!itens.length) return <p className="cp-vazio">Nenhum produto{f.comEstoque ? " com estoque" : ""} aqui.</p>;
  return (
    <>
      {/* sem esta consulta nenhum produto sai marcado como «oculto», como se o vendedor visse tudo */}
      <ErroOpcoes q={vendedor} oque="produtos ocultos para o vendedor" />
      {aoCarregar?.(itens, lista.data.total)}
      <ul className={cartao ? "cp-gc-grade" : "cp-lista"} aria-label="Produtos">
        {cartao ? itens.map((i) => <li key={i.id} className="cp-gc" data-testid="cliente-produto" data-item={i.id}>{cartao(i)}</li>) : itens.map((i) => (
          <Linha key={i.id} i={i} q={f.q} qtd={qtds.get(i.id) ?? 0} carregado={carregado} mudarQtd={mudarQtd} oculto={visaoCompleta && !f.como && !!vendedor.data && !visiveis.has(i.id)} onAbrir={onAbrir} onAdicionar={onAdicionar} onAlternativa={onAlternativa} promos={promos} />
        ))}
      </ul>
      {lista.data.total > itens.length && (
        <button type="button" className="btn cp-mais-itens" onClick={() => setPaginas((p) => p + 1)}>Exibir mais ({lista.data.total - itens.length})</button>
      )}
    </>
  );
}

/**
 * Catálogo do Modo vendedor (VC-03): grupos em sanfona, cartões com foto, «Com estoque», busca instantânea com o trecho
 * destacado, «+» que soma 1 na tabela padrão (com «Desfazer») e a folha do produto ao tocar na linha.
 */
export function CampoCatalogo() {
  // CEL-05: no celular o catálogo é o do novo pedido; o computador e o tablet não baixam aquele pedaço
  return useModoUI() === "celular" ? <Suspense fallback={<div className="cp-centro"><Spinner /></div>}><CatalogoCelular /></Suspense> : <CatalogoAmplo />;
}

/** O que o catálogo faz, no computador e no celular: busca, filtros, grupos, soma ao pedido e folha do produto. */
export function useTelaDoCatalogo() {
  const toast = useToast();
  const carrinho = useCarrinho();
  const [texto, setTexto] = useState("");
  const [q, setQ] = useState("");
  const [comEstoque, setComEstoque] = useState(false);
  const [como, setComo] = useState(() => new URLSearchParams(window.location.search).get("como") === "vendedor");
  const [abertos, setAbertos] = useState<Set<string> | null>(null);
  const [folha, setFolha] = useState<{ item: Item; variacaoId?: string } | null>(null);
  const abrirFolha = useCallback((item: Item) => setFolha({ item }), []);
  // o leitor de código manda o que não achou para a busca (já preenchida, sem esperar o debounce)
  useBuscaPedida(useCallback((codigo: string) => (setTexto(codigo), setQ(codigo)), []));
  useEffect(() => {
    // debounce:ok o leitor de código preenche `q` direto (acima), sem esperar; o hook só devolve o valor atrasado, não aceita escrita imediata
    const t = setTimeout(() => setQ(texto.trim()), 120);
    return () => clearTimeout(t);
  }, [texto]);

  const escopo = useEscopo();
  const filtros: Filtros = { q, comEstoque, como };
  // o resumo (grupos e contagens) vem sem itens: per_page 1
  const resumo = useCatalogo(["campo", "catalogo", "resumo", q, comEstoque, como], escopo, consulta(filtros, { per_page: 1 }));
  // VU-09: busca vazia com «Com estoque» ligado: há resultado sem o filtro? Só pergunta nesse caso
  const buscaVazia = !!q && comEstoque && resumo.data?.total === 0;
  const semFiltro = useCatalogo(["campo", "catalogo", "resumo", q, false, como], escopo, consulta({ ...filtros, comEstoque: false }, { per_page: 1 }), buscaVazia);
  // a contagem da busca anterior (placeholder) não vale para esta
  const semEstoque = buscaVazia && !semFiltro.antiga ? (semFiltro.data?.total ?? 0) : 0;
  const grupos = resumo.data?.grupos ?? [];
  // grupo aberto por padrão: o primeiro (o vendedor já vê foto e preço na 1ª tela)
  const aberto = (g: GrupoCampo) => (abertos ?? new Set(grupos[0] ? [chaveGrupo(grupos[0])] : [])).has(chaveGrupo(g));
  const alternar = (g: GrupoCampo) => {
    const atual = new Set(abertos ?? (grupos[0] ? [chaveGrupo(grupos[0])] : []));
    const k = chaveGrupo(g);
    if (atual.has(k)) atual.delete(k);
    else atual.add(k);
    setAbertos(atual);
  };
  const visaoCompleta = !!resumo.data?.visao_completa;
  const podeVerComo = visaoCompleta || como;

  // estável entre renderizações (as linhas em `memo` não refazem a cada tecla na busca)
  const adicionarCarrinho = carrinho.adicionar;
  const toastRef = useRef(toast);
  toastRef.current = toast;
  const adicionar = useCallback((i: Item) => {
    const { somou, desfazer } = adicionarCarrinho(i);
    const semSaldo = i.tipo !== "servico" && !(saldoVendavel(i, hojeISO()) > 0);
    toastRef.current(`${somou ? "Quantidade aumentada em 1" : "Adicionado"}: ${i.nome}${semSaldo ? (Number(i.estoque) > 0 ? " · estoque vencido" : " · sem estoque na loja") : ""}`, "ok", { rotulo: "Desfazer", aoTocar: desfazer });
  }, [adicionarCarrinho]);

  // ALT-01b: «Ver» num alternativo abre a folha dele (na variação certa); quem não o vê no catálogo é avisado
  const acharAlternativa = useAbrirAlternativa(escopo);
  const abrirAlternativa = useCallback((id: string, codigo: string) => {
    void acharAlternativa(id, codigo).then(
      (a) => (a ? setFolha(a) : toastRef.current(AVISO_FORA_DO_CATALOGO, "erro")),
      (e) => toastRef.current(msgErroLeitura(e, "Não foi possível abrir o produto."), "erro"),
    );
  }, [acharAlternativa]);

  return { carrinho, texto, setTexto, q, comEstoque, setComEstoque, como, setComo, folha, setFolha, abrirFolha, escopo, filtros, resumo, semEstoque, grupos, aberto, alternar, visaoCompleta, podeVerComo, adicionar, abrirAlternativa };
}

function CatalogoAmplo() {
  const { carrinho, texto, setTexto, q, comEstoque, setComEstoque, como, setComo, folha, setFolha, abrirFolha, filtros, resumo, semEstoque, grupos, aberto, alternar, visaoCompleta, podeVerComo, adicionar, abrirAlternativa } = useTelaDoCatalogo();

  return (
    <div className="cp-pg" data-testid="campo-catalogo">
      <CartaoRotaHoje />
      <label className="cp-busca">
        <MagnifyingGlass className="ic" />
        <ComMicrofone aoTexto={setTexto}>
          <input type="search" inputMode="search" placeholder="Buscar produto, código ou marca" aria-label="Buscar produto" value={texto} onChange={(e) => setTexto(e.target.value)} />
        </ComMicrofone>
        {texto && (
          <button type="button" className="cp-busca-x" aria-label="Limpar busca" onClick={() => setTexto("")}>
            <X className="ic" />
          </button>
        )}
      </label>
      <div className="cp-chips" role="group" aria-label="Filtros do catálogo">
        <button type="button" className={`cp-chip ${comEstoque ? "on" : ""}`} aria-pressed={comEstoque} onClick={() => setComEstoque((v) => !v)} data-testid="campo-com-estoque">
          Com estoque
        </button>
        {podeVerComo && (
          <button type="button" className={`cp-chip ${como ? "on" : ""}`} aria-pressed={como} onClick={() => setComo((v) => !v)} data-testid="campo-como-vendedor">
            <Eye className="ic" />Ver como vendedor
          </button>
        )}
      </div>
      {resumo.isPending ? (
        <div className="cp-centro"><Spinner /></div>
      ) : resumo.isError ? (
        <Empty title="Não foi possível carregar o catálogo" text="Confira a conexão e tente novamente." action={<button className="btn" onClick={() => void resumo.refetch()}>Tentar novamente</button>} />
      ) : !resumo.data ? null : !resumo.data.total && semEstoque > 0 ? (
        <Empty title="Nenhum produto com estoque nesta busca" text={`O filtro «Com estoque» está ativado: há ${semEstoque} ${semEstoque === 1 ? "resultado sem estoque" : "resultados sem estoque"} nesta loja.`} action={<button type="button" className="btn" onClick={() => setComEstoque(false)} data-testid="campo-ver-sem-estoque">Ver também sem estoque</button>} />
      ) : !resumo.data.total ? (
        <Empty title={q ? "Nenhum produto encontrado" : "Catálogo vazio"} text={q ? "Tente outro nome ou código." : comEstoque ? "Nenhum produto com estoque nesta loja." : "Nenhum produto disponível para esta loja."} />
      ) : q ? (
        <>
          <p className="cp-resumo" role="status" data-testid="campo-resumo">{resumo.data.total} {resumo.data.total === 1 ? "resultado" : "resultados"} · todas as palavras</p>
          <Itens f={filtros} visaoCompleta={visaoCompleta} onAbrir={abrirFolha} onAdicionar={adicionar} onAlternativa={abrirAlternativa} />
        </>
      ) : (
        <div className="cp-grupos">
          {grupos.map((g) => {
            const k = chaveGrupo(g);
            const nPedido = carrinho.qtdNoGrupo(g.id ?? null);
            return (
              <section key={k} className={`cp-grupo ${aberto(g) ? "aberto" : ""}`} data-testid="campo-grupo">
                <button type="button" className="cp-gh" aria-expanded={aberto(g)} onClick={() => alternar(g)}>
                  <CaretDown className="ic cv" />
                  <span className="cp-gn">{g.nome}</span>
                  {nPedido > 0 && <span className="cp-nop" data-testid="campo-grupo-pedido">{nPedido} no pedido</span>}
                  <span className="cp-n num">{g.quantidade}</span>
                </button>
                {aberto(g) && <Itens grupo={k} f={filtros} visaoCompleta={visaoCompleta} onAbrir={abrirFolha} onAdicionar={adicionar} onAlternativa={abrirAlternativa} />}
              </section>
            );
          })}
        </div>
      )}
      {podeVerComo && !como && visaoCompleta && (
        <p className="cp-faixa"><Eye className="ic" />Visão do proprietário: todos os produtos, inclusive os ocultos para o vendedor</p>
      )}
      {como && (
        <p className="cp-faixa"><Storefront className="ic" />Visão do vendedor: apenas produtos com estoque ou de grupo liberado</p>
      )}
      {folha && <FolhaProduto key={`${folha.item.id}:${folha.variacaoId ?? ""}`} item={folha.item} variacaoInicial={folha.variacaoId} onAlternativa={abrirAlternativa} onClose={() => setFolha(null)} />}
    </div>
  );
}
