// CEL-09A: tela de Produtos no celular — abre por padrão em «Produtos por grupo» (opção B, ype-b.webp / ype-c.webp)
// com alternância salva no aparelho para a lista completa (produtos.webp). Reutiliza `ColunaGrupos`, `LinhaProdutoGrupo`,
// `ListaVariacoesGrupo`, `ResumoProdutoFolha`, `VisorFoto`, `Leitor`, `FolhaDeFiltros` e os mesmos ganchos da lista desktop.
import type { Schemas } from "@nitrous/api-client";
import {
  BookOpenText,
  CheckSquare,
  CurrencyCircleDollar,
  DotsThreeVertical,
  DownloadSimple,
  FileCode,
  FolderSimple,
  ListBullets,
  Package,
  Plus,
  Printer,
  SlidersHorizontal,
  Square,
  Tag,
  Trash,
  UploadSimple,
  X,
} from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useRouterState } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useState } from "react";
import { useBuscaNoFiltro } from "../../../lib/debounce";
import { msgErroSimples } from "../../../lib/erro";
import { useEstadoDaTela, useReiniciarNaTela } from "../../../lib/estado-da-tela";
import { brl, contagem } from "../../../lib/format";
import { useConfigGerais } from "../../../lib/gerais";
import { estoqueExibido } from "../../../lib/estoque-cor";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { parseNum, qtd } from "../../../lib/numeros";
import { usePrefLocal } from "../../../lib/prefs-local";
import { useSegurar } from "../../../lib/segurar";
import { api, useCan, useMe } from "../../../lib/session";
import { sinalDeLeitura } from "../../../lib/sinal-leitura";
import { soSemelhantes, tituloSemelhantes } from "../../../lib/trechos";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { EsqueletoLista, SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Leitor } from "../../../ui/celular/Leitor";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import {
  BotaoExpandirVariacoes,
  ColunaGrupos,
  LinhaProdutoGrupo,
  LinhaVariacaoGrupo,
  ListaVariacoesGrupo,
  unirUnidade,
  type GrupoDaColuna,
} from "../../../ui/celular/ProdutosPorGrupo";
import { ResumoProdutoFolha, type PreviaProdutoResumo } from "../../../ui/celular/ResumoProdutoFolha";
import { PERM_CAMPO } from "../../../shell/modo-campo";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { useSelecao } from "../../../ui/celular/useSelecao";
import { galeriaDeVariacoes, useVisorDaTela, type FotoDoVisor } from "../../../ui/celular/VisorFoto";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../../ui/ErroCarregar";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { CarregarMais } from "../../../ui/ListaCartoes";
import { Microfone } from "../../../ui/Microfone";
import { Empty, Spinner } from "../../../ui/ui";
import { useExportarLista } from "../../../ui/useExportarLista";
import { AjustarPrecosModal, AjustarProdutosModal } from "../Auxiliares";
import { CatalogoModal } from "../Catalogo";
import { nomeGrupo, useExtras, useGrupos, useTabelas } from "../comum";
import {
  contarFiltrosAtivosItens,
  filtrosDoEndereco,
  useAcoesMassaItens,
  VAZIO_FILTROS_ITENS,
  type FiltrosItens,
} from "../itens-lista-dados";
import { useTagsProduto } from "../../marketing/Etiquetas";
import { MenuTagsLote } from "../TagsLote";
import { FiltroProdutosFolha, type OrdemListaProdutos } from "./FiltroProdutosFolha";
import "./itens-celular.css";

type ItemResumo = Schemas["ItemResumo"];
type CodigoResolvido = Schemas["CodigoResolvido"];
type ModoVisao = "grupos" | "lista";

// a lista do celular carrega mais, sem página para voltar a 1
const semPagina = () => undefined;

const CHAVE_MODO = "nitrous:produtos-cel:modo";

/**
 * O preço que a linha mostra, na folha e no leitor: o que a lista devolve, já com a tabela da loja. A variação sem preço
 * segue o produto.
 */
const precoNaLinha = (p: ItemResumo, v?: { valor_venda?: string }) => v?.valor_venda || p.valor_venda;

/** A prévia da folha leva o preço e o estoque da lista, com o nome da loja a que o número pertence. */
function previaDoResumo(p: ItemResumo, lojaId: string, estoqueRotulo: string): PreviaProdutoResumo {
  return {
    lojaId,
    estoqueRotulo,
    nome: p.nome,
    codigo: p.codigo,
    foto_id: p.foto_id,
    valor_venda: precoNaLinha(p),
    estoque: p.estoque,
    minimo: p.minimo,
    unidade_sigla: p.unidade_sigla,
    possui_variacoes: p.possui_variacoes,
    variacoes: p.variacoes?.map((v) => ({
      id: v.id,
      variacao: v.variacao,
      codigo: v.codigo,
      valor_venda: precoNaLinha(p, v),
      estoque: v.estoque,
      minimo: v.minimo,
      foto_id: v.foto_id ?? p.foto_id,
    })),
  };
}

function fotosDoProduto(p: ItemResumo, variacaoId?: string): { fotos: FotoDoVisor[]; indice: number } | null {
  if (p.possui_variacoes && p.variacoes?.length) {
    const fotos = galeriaDeVariacoes(p.variacoes, p.nome, p.foto_id);
    // o toque na foto do produto abre a foto dele, nunca a de uma variação
    if (!variacaoId && p.foto_id && !fotos.some((x) => x.id === p.foto_id)) fotos.unshift({ id: p.foto_id, titulo: p.nome });
    const alvo = p.variacoes.find((v) => v.id === variacaoId)?.foto_id ?? p.foto_id;
    if (fotos.length > 0) return { fotos, indice: Math.max(0, fotos.findIndex((x) => x.id === alvo)) };
  }
  if (!p.foto_id) return null;
  return { fotos: [{ id: p.foto_id, titulo: p.nome }], indice: 0 };
}

/** Um código lido e a linha do produto na lista (preço da loja, variações e estoque); sem linha quando o item não é da loja. */
type Achado = { lido: CodigoResolvido; linha?: ItemResumo };

const precoDoAchado = ({ lido, linha }: Achado) => (linha ? precoNaLinha(linha, linha.variacoes?.find((v) => v.id === lido.item_id)) : lido.valor);

export default function ProdutosCelular() {
  const can = useCan();
  const { data: me } = useMe();
  const nav = useNavigate();
  const busca = useRouterState({ select: (s) => s.location.searchStr });
  const segurar = useSegurar();

  const [iniciais] = useState<FiltrosItens>(() => filtrosDoEndereco(busca));
  const [modoVisao, setModoVisao] = usePrefLocal<ModoVisao>(CHAVE_MODO, "grupos", (v): v is ModoVisao => v === "grupos" || v === "lista");
  // o que a pessoa escolheu ou digitou fica no estado da tela (as chaves são as da vista do computador): girar o aparelho
  // troca a vista sem perder nada
  const [f, setF] = useEstadoDaTela<FiltrosItens>("itens:f", iniciais);
  const [q, setQ] = useEstadoDaTela("itens:q", iniciais.q);
  const [ordem, setOrdem] = useEstadoDaTela<OrdemListaProdutos>("itens:ordem", { campo: "nome", ordem: "asc" });
  const [grupoAtivo, setGrupoAtivo] = useEstadoDaTela("itens:grupo", iniciais.grupo_id);
  const [expandida, setExpandida] = useEstadoDaTela("itens:expandida", "");

  // a vista do computador zera os filtros ao abrir; aberta depois desta, ela tem de manter os que já estão na tela
  useReiniciarNaTela("itens:filtros", "produtos", () => undefined);
  const chaveSearch = JSON.stringify(filtrosDoEndereco(busca));
  const [enderecoVisto, setEnderecoVisto] = useEstadoDaTela("itens:endereco", chaveSearch);
  useEffect(() => {
    if (enderecoVisto === chaveSearch) return;
    setEnderecoVisto(chaveSearch);
    const prox = filtrosDoEndereco(busca);
    setF(prox);
    setQ(prox.q);
    setGrupoAtivo(prox.grupo_id);
  }, [busca, chaveSearch, enderecoVisto, setEnderecoVisto, setF, setQ, setGrupoAtivo]);

  const [filtrosAbertos, setFiltrosAbertos] = useState(false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [leitorAberto, setLeitorAberto] = useState(false);
  const [resLeitor, setResLeitor] = useState<string>("");
  const [achadosLeitor, setAchadosLeitor] = useState<Achado[]>([]);
  const [loteAcoesAberto, setLoteAcoesAberto] = useState(false);
  const [loteGrupoAberto, setLoteGrupoAberto] = useState(false);
  const [loteTagsAberto, setLoteTagsAberto] = useState(false);

  const [resumoAberto, setResumoAberto] = useEstadoDaTela<{ id: string; variacaoId?: string; previa?: PreviaProdutoResumo } | null>("itens:resumo", null);
  const [, setVisor] = useVisorDaTela();
  const [ajuste, setAjuste] = useEstadoDaTela("itens:ajuste", false);
  const [ajusteProdutos, setAjusteProdutos] = useEstadoDaTela("itens:ajuste-produtos", false);
  const [catalogo, setCatalogo] = useEstadoDaTela("itens:catalogo", false);

  const selecao = useSelecao("itens:selecao");
  const lojas = useLojas();
  const grupos = useGrupos();
  const tagsProduto = useTagsProduto(true);
  const tabelas = useTabelas();
  const extras = useExtras("produto");
  // erro-silencioso: só decide se o filtro de localização aparece; sem a configuração a lista fica como com a chave desligada
  const gerais = useConfigGerais();
  const localizar = !!gerais.data?.localizacao_estoque;
  const lojaEfetiva = f.loja_id === "todas" ? "" : f.loja_id || me?.loja_atual?.id || "";
  const prontoParaBuscar = Boolean(f.loja_id || me);
  const nomeDaLoja = lojas.data?.find((l) => l.id === lojaEfetiva)?.nome ?? (lojaEfetiva === me?.loja_atual?.id ? me?.loja_atual?.nome : "");
  const rotuloEstoque = !lojaEfetiva ? "Estoque em todas as lojas" : nomeDaLoja ? `Estoque na loja ${nomeDaLoja}` : "Estoque";
  // erro-silencioso: só os números dos atalhos de situação do estoque e contagem de «Sem grupo»; a lista tem o erro próprio
  const resumo = useQuery({
    queryKey: ["produtos", "resumo", lojaEfetiva],
    enabled: prontoParaBuscar,
    queryFn: () => api.call(api.client.GET("/produtos/resumo", { params: { query: { loja_id: lojaEfetiva || undefined } } })),
  });
  const { massa, propsMassa, confirmNode } = useAcoesMassaItens("produtos", selecao.marcados, selecao.sair);
  // o arquivo segue a loja da tela (a atual, quando nenhuma foi escolhida)
  const { exportar, baixando, node: exportacaoNode } = useExportarLista({ rota: "produtos", sort: ordem, f: { ...f, loja_id: lojaEfetiva }, ignorar: ["fornecedor_nome"] });

  const executarMassa = (body: { acao: "ativar" | "inativar" | "excluir" | "trocar_grupo"; grupo_id?: string }) => {
    if (massa.isPending) return;
    massa.mutate(body);
  };

  useBuscaNoFiltro(q, setF, semPagina);

  // Grupos raiz (pai_id nulo) ordenados alfabeticamente + «Sem grupo» no fim
  const todosGrupos = useMemo(() => grupos.data ?? [], [grupos.data]);
  const subgruposPorPai = useMemo(() => {
    const mapa = new Map<string, Schemas["GrupoProduto"][]>();
    for (const g of todosGrupos) {
      if (!g.pai_id) continue;
      const l = mapa.get(g.pai_id) ?? [];
      l.push(g);
      mapa.set(g.pai_id, l);
    }
    for (const l of mapa.values()) l.sort((a, b) => a.nome.localeCompare(b.nome, "pt-BR", { sensitivity: "base" }));
    return mapa;
  }, [todosGrupos]);

  // todos os grupos abaixo de um grupo, em qualquer nível
  const descendentes = useCallback(
    (id: string) => {
      const vistos = new Set<string>();
      const fila = [id];
      const achados: Schemas["GrupoProduto"][] = [];
      for (let i = 0; i < fila.length; i++) {
        for (const g of subgruposPorPai.get(fila[i]) ?? []) {
          if (vistos.has(g.id)) continue;
          vistos.add(g.id);
          fila.push(g.id);
          achados.push(g);
        }
      }
      return achados;
    },
    [subgruposPorPai],
  );

  // a coluna só aparece depois que os grupos e a contagem de «Sem grupo» respondem: senão «Sem grupo» aparecia sozinho e ficava escolhido
  const gruposProntos = !grupos.isPending && !resumo.isPending;
  const gruposColuna = useMemo<GrupoDaColuna[]>(() => {
    if (!gruposProntos) return [];
    const raizes: GrupoDaColuna[] = todosGrupos
      .filter((g) => !g.pai_id)
      .sort((a, b) => a.nome.localeCompare(b.nome, "pt-BR", { sensitivity: "base" }))
      .map((g) => ({ chave: g.id, nome: g.nome, fotoId: g.foto_id ?? descendentes(g.id).find((s) => s.foto_id)?.foto_id ?? null }));
    const temSemGrupo = (resumo.data?.sem_grupo ?? 0) > 0 || raizes.length === 0 || grupoAtivo === "sem";
    if (temSemGrupo) raizes.push({ chave: "sem", nome: "Sem grupo", fotoId: null });
    return raizes;
  }, [gruposProntos, todosGrupos, descendentes, resumo.data?.sem_grupo, grupoAtivo]);

  const grupoSelecionado = gruposColuna.find((g) => g.chave === grupoAtivo) ?? gruposColuna[0];
  const subgruposDoAtual = useMemo(
    () => (grupoSelecionado && grupoSelecionado.chave !== "sem" ? descendentes(grupoSelecionado.chave) : []),
    [grupoSelecionado, descendentes],
  );

  const qtdFiltros = contarFiltrosAtivosItens(f);
  const emBuscaOuFiltro = Boolean(f.q.trim() || qtdFiltros > 0);
  const usandoGrupos = modoVisao === "grupos" && !emBuscaOuFiltro && !selecao.ativa;

  const queryBase = useMemo(() => {
    const o: Record<string, string | number | boolean> = {};
    if (lojaEfetiva) o.loja_id = lojaEfetiva;
    for (const [k, v] of Object.entries(f)) {
      if (!v || k === "fornecedor_nome" || k === "loja_id") continue;
      o[k] = v;
    }
    return o;
  }, [f, lojaEfetiva]);

  // Consulta por grupo (paginada, só o grupo escolhido, com variações e todos os níveis abaixo dele)
  const listaGrupo = useListaPaginada(
    ["produtos", "cel-grupo", grupoSelecionado?.chave ?? "", lojaEfetiva, subgruposDoAtual.length > 0],
    (page, perPage) =>
      api.call(
        api.client.GET("/produtos", {
          params: {
            query: {
              page,
              per_page: perPage,
              grupo_id: grupoSelecionado!.chave,
              incluir_subgrupos: true,
              loja_id: lojaEfetiva || undefined,
              sort: subgruposDoAtual.length > 0 ? "subgrupo" : "nome",
              order: "asc",
              com_variacoes: true,
            } as never,
          },
        }),
      ),
    // sem manter a lista anterior: o cabeçalho novo com os produtos do grupo antigo engana
    { enabled: usandoGrupos && Boolean(grupoSelecionado) && prontoParaBuscar, manterAnterior: false },
  );

  // Consulta de busca global (todos os grupos) ou lista completa (paginada)
  const listaCompleta = useListaPaginada(
    ["produtos", "cel-lista", queryBase, ordem],
    (page, perPage) =>
      api.call(
        api.client.GET("/produtos", {
          params: {
            query: {
              ...queryBase,
              page,
              per_page: perPage,
              sort: f.q.trim() ? undefined : ordem.campo,
              order: f.q.trim() ? undefined : ordem.ordem,
              // o resumo aberto pela linha mostra o preço e o estoque de cada variação com as regras desta lista
              com_variacoes: true,
            } as never,
          },
        }),
      ),
    { enabled: !usandoGrupos && prontoParaBuscar },
  );

  const itensGrupo = useMemo(() => listaGrupo.data?.items ?? [], [listaGrupo.data?.items]);
  const itensLista = listaCompleta.data?.items ?? [];

  // Separa os itens do grupo selecionado em diretos + uma seção por subgrupo, na ordem em que o servidor os manda
  const secoesSubgrupo = useMemo(() => {
    if (!subgruposDoAtual.length) return [{ id: "", titulo: "", itens: itensGrupo }];
    const porId = new Map(subgruposDoAtual.map((g) => [g.id, g]));
    const diretos: ItemResumo[] = [];
    const porSub = new Map<string, ItemResumo[]>();
    for (const it of itensGrupo) {
      if (it.grupo_id && porId.has(it.grupo_id)) porSub.set(it.grupo_id, [...(porSub.get(it.grupo_id) ?? []), it]);
      else diretos.push(it);
    }
    const blocos: { id: string; titulo: string; itens: ItemResumo[] }[] = [];
    if (diretos.length) blocos.push({ id: "diretos", titulo: "", itens: diretos });
    for (const [id, lista] of porSub) {
      const g = porId.get(id)!;
      // filho direto pelo nome; níveis abaixo com o nome do pai na frente
      blocos.push({ id, titulo: g.pai_id === grupoSelecionado?.chave ? g.nome : nomeGrupo(g), itens: lista });
    }
    return blocos;
  }, [subgruposDoAtual, itensGrupo, grupoSelecionado]);

  const abrirFoto = (p: ItemResumo, variacaoId?: string) => {
    const res = fotosDoProduto(p, variacaoId);
    if (res) setVisor(res);
  };

  const abrirResumo = (p: ItemResumo, variacaoId?: string) => {
    setResumoAberto({ id: p.id, variacaoId, previa: previaDoResumo(p, lojaEfetiva, rotuloEstoque) });
  };

  // «Vender»: o pedido começa no catálogo, que abre este produto (ou a variação escolhida) para receber a quantidade
  const vender = (produtoId: string, variacaoId?: string) =>
    void nav({ to: "/campo", search: { vender: variacaoId ?? produtoId, busca: resumoAberto?.previa?.nome ?? "" } as never });

  const abrirDoLeitor = (achado: Achado) => {
    const { lido, linha } = achado;
    setResumoAberto({
      id: lido.pai_id ?? lido.item_id,
      variacaoId: lido.pai_id ? lido.item_id : undefined,
      previa: linha
        ? previaDoResumo(linha, lojaEfetiva, rotuloEstoque)
        : { nome: lido.nome, codigo: lido.codigo, unidade_sigla: lido.unidade_sigla, valor_venda: lido.valor },
    });
  };

  const lerCodigo = async (codigo: string) => {
    const limpo = codigo.trim();
    if (!limpo) return;
    setResLeitor("Buscando código…");
    setAchadosLeitor([]);
    try {
      const achados = await api.call(api.client.GET("/itens/por-codigo", { params: { query: { codigo: limpo } } }));
      sinalDeLeitura(achados.length > 0 ? "ok" : "erro", true);
      if (achados.length === 0) {
        setResLeitor(`Nenhum produto encontrado com o código ${limpo}.`);
        return;
      }
      // o preço e o estoque do achado são os da linha dele nesta lista, com a mesma loja
      const ids = [...new Set(achados.map((a) => a.pai_id ?? a.item_id))];
      const pagina = await api.call(
        api.client.GET("/produtos", { params: { query: { ids: ids.join(","), com_variacoes: true, loja_id: lojaEfetiva || undefined, per_page: ids.length } as never } }),
      );
      const comLinha = achados.map((lido) => ({ lido, linha: pagina.items?.find((p) => p.id === (lido.pai_id ?? lido.item_id)) }));
      if (comLinha.length === 1) {
        setLeitorAberto(false);
        setResLeitor("");
        abrirDoLeitor(comLinha[0]);
        return;
      }
      setResLeitor(`${contagem(comLinha.length, "produto encontrado", "produtos encontrados")}. Selecione um abaixo.`);
      setAchadosLeitor(comLinha);
    } catch (e) {
      setResLeitor(msgErroSimples(e, "Não foi possível consultar o código."));
    }
  };

  // nos grupos, o total de produtos; na lista, o total do que a busca e os filtros deixaram
  // sem a resposta ainda não há total: «0 produtos» durante a carga seria falso
  const totalGeral = usandoGrupos ? resumo.data?.total : listaCompleta.data?.total;
  const totalGruposReais = todosGrupos.filter((g) => !g.pai_id).length;
  const subtituloTopo =
    totalGeral === undefined
      ? undefined
      : usandoGrupos && totalGruposReais > 0
        ? `${contagem(totalGeral, "produto", "produtos")} em ${contagem(totalGruposReais, "grupo", "grupos")}`
        : contagem(totalGeral, "produto", "produtos");

  const acoesMais: AcaoDaFolha[] = [
    ...(can("itens.produtos.criar") ? [{ rotulo: "Novo produto", icone: Plus, aoTocar: () => void nav({ to: "/itens/produtos/novo" }) }] : []),
    {
      rotulo: "Selecionar",
      icone: CheckSquare,
      aoTocar: () => selecao.entrar(),
    },
    { rotulo: "Etiquetas", icone: Printer, aoTocar: () => void nav({ to: "/itens/etiquetas" }) },
    { rotulo: "Catálogo para o cliente", icone: BookOpenText, aoTocar: () => setCatalogo(true) },
    ...(can("itens.produtos.editar")
      ? [
          { rotulo: "Ajustar preços em massa", icone: CurrencyCircleDollar, aoTocar: () => setAjuste(true) },
          { rotulo: "Reajustar preços", icone: SlidersHorizontal, aoTocar: () => void nav({ to: "/itens/reajuste-precos" }) },
        ]
      : []),
    ...(can("itens.produtos.importar") ? [{ rotulo: "Importar planilha", icone: UploadSimple, aoTocar: () => void nav({ to: "/itens/produtos/importar" }) }] : []),
    ...(can("fiscal.notas.criar")
      ? [{ rotulo: "Importar de notas fiscais (XML)", icone: FileCode, aoTocar: () => void nav({ to: "/fiscal/importar-xml", search: { cadastrar: "produtos" } as never }) }]
      : []),
    ...(can("itens.produtos.exportar")
      ? [
          { rotulo: "Exportar Excel (.xlsx)", icone: DownloadSimple, aoTocar: () => { if (!baixando) void exportar("xlsx"); } },
          { rotulo: "Exportar CSV", icone: DownloadSimple, aoTocar: () => { if (!baixando) void exportar("csv"); } },
        ]
      : []),
  ];

  const acoesLote: AcaoDaFolha[] = [
    ...(propsMassa.podeEditar
      ? [
          { rotulo: "Ativar", aoTocar: () => executarMassa({ acao: "ativar" }) },
          { rotulo: "Inativar", aoTocar: () => executarMassa({ acao: "inativar" }) },
          { rotulo: "Alterar grupo", icone: FolderSimple, aoTocar: () => setLoteGrupoAberto(true) },
          { rotulo: "Ajustar produtos", icone: SlidersHorizontal, aoTocar: () => setAjusteProdutos(true) },
          { rotulo: "Tags", icone: Tag, aoTocar: () => setLoteTagsAberto(true) },
        ]
      : []),
    { rotulo: "Etiquetas", icone: Printer, aoTocar: () => { void nav({ to: "/itens/etiquetas", search: { ids: [...selecao.marcados].join(",") } as never }); } },
    ...(propsMassa.podeExcluir
      ? [
          {
            rotulo: "Excluir",
            icone: Trash,
            perigo: true,
            aoTocar: async () => {
              const n = selecao.marcados.size;
              if (await propsMassa.confirm(`Excluir ${contagem(n, "produto", "produtos")}?`, propsMassa.confirmarExclusao.detalhe, "Excluir", true)) {
                executarMassa({ acao: "excluir" });
              }
            },
          },
        ]
      : []),
  ];

  const renderItemGrupo = (p: ItemResumo) => {
    const est = estoqueExibido(p.estoque, p.minimo, p.unidade_sigla);
    const temDisp = p.reservado != null && parseNum(p.reservado) !== 0;
    const aberta = p.possui_variacoes && expandida === p.id;
    const vars = p.variacoes ?? [];
    return (
      <LinhaProdutoGrupo
        key={p.id}
        fotoId={p.foto_id}
        nomeTexto={p.nome}
        nome={
          <>
            {unirUnidade(p.nome)}
            {!p.ativo && <> <span className="status s-draft">Inativo</span></>}
          </>
        }
        expandida={aberta}
        testid="produto-grupo-item"
        itemId={p.id}
        aoTocarFoto={p.foto_id ? () => abrirFoto(p) : undefined}
        aoTocar={p.possui_variacoes ? () => setExpandida((a) => (a === p.id ? "" : p.id)) : () => abrirResumo(p)}
        rotuloTocar={p.possui_variacoes ? `${aberta ? "Recolher" : "Expandir"} variações de ${p.nome}` : `Abrir resumo de ${p.nome}`}
        colunas={
          p.possui_variacoes
            ? [
                { titulo: "Variações", valor: String(vars.length) },
                {
                  titulo: "Estoque",
                  tom: est.tom,
                  valor: (
                    <>
                      {est.texto}
                      {temDisp && (
                        <small className={parseNum(p.disponivel) < 0 ? "estq neg" : "muted"} data-testid="disponivel-lista">
                          {" "}· disp. {qtd(p.disponivel)}
                        </small>
                      )}
                      {est.baixo && <span className="sr-only"> (estoque baixo)</span>}
                    </>
                  ),
                },
              ]
            : [
                { titulo: "Preço", valor: brl(precoNaLinha(p)) },
                {
                  titulo: "Estoque",
                  tom: est.tom,
                  fim: true,
                  valor: (
                    <>
                      {est.texto}
                      {temDisp && (
                        <small className={parseNum(p.disponivel) < 0 ? "estq neg" : "muted"} data-testid="disponivel-lista">
                          {" "}· disp. {qtd(p.disponivel)}
                        </small>
                      )}
                      {est.baixo && <span className="sr-only"> (estoque baixo)</span>}
                    </>
                  ),
                },
              ]
        }
        controle={
          p.possui_variacoes ? (
            <BotaoExpandirVariacoes
              expandida={aberta}
              rotulo={`${aberta ? "Recolher" : "Expandir"} variações de ${p.nome}`}
              aoTocar={() => setExpandida((a) => (a === p.id ? "" : p.id))}
            />
          ) : undefined
        }
        variacoes={
          aberta ? (
            <ListaVariacoesGrupo rotulo={`Variações de ${p.nome}`}>
              {vars.map((v) => {
                const ev = estoqueExibido(v.estoque, v.minimo, p.unidade_sigla);
                const fotoVar = v.foto_id ?? p.foto_id;
                return (
                  <LinhaVariacaoGrupo
                    key={v.id}
                    fotoId={fotoVar}
                    nome={v.variacao}
                    testid="produto-variacao-item"
                    aoTocarFoto={fotoVar ? () => abrirFoto(p, v.id) : undefined}
                    aoTocar={() => abrirResumo(p, v.id)}
                    colunas={[
                      { titulo: "Preço", valor: brl(precoNaLinha(p, v)) },
                      {
                        titulo: "Estoque",
                        tom: ev.tom,
                        fim: true,
                        valor: (
                          <>
                            {ev.texto}
                            {ev.baixo && <span className="sr-only"> (estoque baixo)</span>}
                          </>
                        ),
                      },
                    ]}
                  />
                );
              })}
            </ListaVariacoesGrupo>
          ) : undefined
        }
      />
    );
  };

  const renderItemLista = (p: ItemResumo) => {
    const est = estoqueExibido(p.estoque, p.minimo, p.unidade_sigla);
    const selLinha = selecao.daLinha(p.id);
    const gestos = !selLinha ? segurar(() => selecao.entrar(p.id)) : undefined;
    const temDisp = p.reservado != null && parseNum(p.reservado) !== 0;
    return (
      <LinhaProduto
        key={p.id}
        className="it-cel-lp-caixa"
        data-testid="produto-lista-item"
        foto={p.foto_id}
        toqueFoto={{ rotulo: `Ampliar a foto de ${p.nome}`, aoTocar: () => abrirFoto(p) }}
        toque={{ ...gestos, onClick: () => (selLinha ? selLinha.alternar() : abrirResumo(p)) }}
        marca={
          selLinha && (
            <button type="button" role="checkbox" aria-checked={selLinha.marcada} aria-label={`Selecionar ${p.nome}`} className="cel-topo-bt" onClick={selLinha.alternar}>
              {selLinha.marcada ? <CheckSquare className="cel-caixa marcada" weight="fill" aria-hidden="true" /> : <Square className="cel-caixa" aria-hidden="true" />}
            </button>
          )
        }
        nome={
          <>
            {unirUnidade(p.nome)}
            {!p.ativo && <> <span className="status s-draft">Inativo</span></>}
          </>
        }
        secundaria={juntar(
          p.grupo_nome || "Sem grupo",
          p.possui_variacoes && "Com variações",
          temDisp && (
            <span className={parseNum(p.disponivel) < 0 ? "estq neg" : undefined} data-testid="disponivel-lista">
              disp. {qtd(p.disponivel)}
            </span>
          ),
        )}
        colunas={[
          { titulo: "Código", valor: <span className="mono">{p.codigo}</span> },
          { titulo: "Preço", valor: brl(precoNaLinha(p)) },
          {
            titulo: "Estoque",
            tom: est.tom,
            valor: (
              <>
                {est.texto}
                {est.baixo && <span className="sr-only"> (estoque baixo)</span>}
              </>
            ),
          },
        ]}
      />
    );
  };

  const situacaoPilula = f.ativo === "false" ? "inativos" : f.situacao_estoque;

  return (
    <div className="it-cel" data-testid="produtos-celular">
      <Tela
        nome="produtos"
        topo={
          selecao.ativa ? (
            <TopoSelecao
              titulo={contagem(selecao.marcados.size, "produto selecionado", "produtos selecionados")}
              aoFechar={selecao.sair}
              aoSelecionarTodos={() => selecao.alternarTodos(itensLista.map((i) => i.id))}
              rotuloTodos="Selecionar todos"
            />
          ) : (
            <Topo
              titulo="Produtos"
              subtitulo={subtituloTopo}
              acoes={[
                {
                  rotulo: modoVisao === "grupos" ? "Exibir em lista" : "Exibir por grupo",
                  icone: modoVisao === "grupos" ? ListBullets : FolderSimple,
                  aoTocar: () => setModoVisao(modoVisao === "grupos" ? "lista" : "grupos"),
                },
                {
                  rotulo: "Mais",
                  icone: DotsThreeVertical,
                  aoTocar: () => setMaisAberto(true),
                },
              ]}
            />
          )
        }
        rodape={
          selecao.ativa ? (
            <RodapeTarefa
              resumo={{ rotulo: "Selecionados", valor: String(selecao.marcados.size) }}
              acao={{
                rotulo: "Ações em lote",
                aoTocar: () => { setLoteAcoesAberto(true); },
                falta: selecao.marcados.size ? null : { texto: "Selecione ao menos um produto", ir: () => undefined },
              }}
            />
          ) : undefined
        }
      >
        <div className="it-cel-busca-area">
          <BuscaCelular
            rotulo={modoVisao === "grupos" ? "Produto, código ou grupo" : "Nome, código ou marca"}
            valor={q}
            aoMudar={setQ}
            ditado={<Microfone aoTexto={setQ} />}
            aoLerCodigo={() => {
              setResLeitor("");
              setAchadosLeitor([]);
              setLeitorAberto(true);
            }}
            aoFiltrar={() => setFiltrosAbertos(true)}
            filtrosAtivos={qtdFiltros}
            testid="busca-lista"
          />

          {modoVisao === "lista" && !selecao.ativa && (
            <div className="it-cel-pilulas">
              <Pilulas
                rotulo="Situação do estoque"
                valor={situacaoPilula}
                opcoes={[
                  { valor: "", rotulo: "Todos", quantidade: resumo.data?.total },
                  { valor: "zerado", rotulo: "Esgotados", quantidade: resumo.data?.zerado },
                  { valor: "abaixo_minimo", rotulo: "Abaixo do mínimo", quantidade: resumo.data?.abaixo_minimo },
                  { valor: "acima_maximo", rotulo: "Acima do máximo", quantidade: resumo.data?.acima_maximo },
                  { valor: "negativo", rotulo: "Negativo", quantidade: resumo.data?.negativo },
                  { valor: "inativos", rotulo: "Inativos", quantidade: resumo.data?.inativos },
                ]}
                aoEscolher={(v) => {
                  if (v === "inativos") setF((x) => ({ ...x, ativo: x.ativo === "false" ? "" : "false", situacao_estoque: "" }));
                  else setF((x) => ({ ...x, situacao_estoque: v, ativo: v === "" ? "" : x.ativo }));
                }}
              />
            </div>
          )}

          {(lojas.data?.length ?? 0) > 1 && prontoParaBuscar && (
            <p className="it-cel-escopo" data-testid="produtos-escopo-estoque">{rotuloEstoque}</p>
          )}

          {emBuscaOuFiltro && (
            <div className="it-cel-chips-ativos">
              <button
                type="button"
                className="it-cel-limpar"
                onClick={() => {
                  setF(VAZIO_FILTROS_ITENS);
                  setQ("");
                }}
              >
                <X aria-hidden="true" />
                Limpar filtros
              </button>
            </div>
          )}
        </div>

        <ErroApoio consultas={[[lojas, OQUE.lojas], [grupos, OQUE.grupos], [tagsProduto, "as tags"], [tabelas, OQUE.tabelas], [extras, OQUE.extras]]} />

        {usandoGrupos && !gruposProntos ? (
          grupos.isPaused || resumo.isPaused ? <SemConexao detalhe="Os grupos são exibidos quando a conexão retornar." /> : <EsqueletoLista linhas={5} />
        ) : usandoGrupos ? (
          <div className="cel-pg-colunas" data-testid="produtos-por-grupo">
            <ColunaGrupos
              grupos={gruposColuna}
              escolhido={grupoSelecionado?.chave ?? ""}
              aoEscolher={(chave) => {
                setExpandida("");
                setGrupoAtivo(chave);
              }}
              testidItem="produto-grupo-btn"
            />
            <section className="cel-pg-painel" aria-label={grupoSelecionado?.nome ?? "Produtos do grupo"} data-testid="produtos-grupo-painel">
              <header className="cel-pg-cab">
                <h2>{grupoSelecionado?.nome ?? "Produtos"}</h2>
                {listaGrupo.data && <span>{contagem(listaGrupo.data.total, "produto", "produtos")}</span>}
              </header>
              <CorpoDaLista
                q={listaGrupo}
                oque="os produtos do grupo"
                carregando={<EsqueletoLista linhas={5} />}
                vazio={
                  listaGrupo.data && itensGrupo.length === 0 ? (
                    <Empty
                      icon={<Package className="ic" />}
                      title="Nenhum produto neste grupo"
                      text="Cadastre um produto ou selecione outro grupo na coluna ao lado."
                      action={
                        can("itens.produtos.criar") ? (
                          <Link to="/itens/produtos/novo" className="btn primary cel-bt">
                            <Plus className="ic" />
                            Cadastrar produto
                          </Link>
                        ) : undefined
                      }
                    />
                  ) : null
                }
              >
                {() => (
                  <>
                    <AvisoAtualizar q={listaGrupo} />
                    {secoesSubgrupo.map((sec) => (
                      <div key={sec.id || "principal"}>
                        {sec.titulo && <h3 className="cel-pg-subgrupo">{sec.titulo}</h3>}
                        <ul className="cel-pg-lista" aria-label={sec.titulo || grupoSelecionado?.nome || "Produtos"}>
                          {sec.itens.map(renderItemGrupo)}
                        </ul>
                      </div>
                    ))}
                    <CarregarMais lista={listaGrupo} />
                  </>
                )}
              </CorpoDaLista>
            </section>
          </div>
        ) : (
          <>
            {f.q.trim() && itensLista.length > 0 && soSemelhantes(f.q, itensLista) && (
              <p className="it-cel-semelhantes" role="status">
                {tituloSemelhantes(f.q)}
              </p>
            )}
            <ListaCelular
              consulta={listaCompleta}
              oque="os produtos"
              rotulo="Produtos"
              itens={itensLista}
              chave={(p) => p.id}
              marca={(p) => selecao.daLinha(p.id)?.marcada}
              paginacao={listaCompleta}
              vazio={
                <Empty
                  icon={<Package className="ic" />}
                  title={emBuscaOuFiltro ? "Nenhum resultado com esses filtros" : "Cadastre o primeiro produto"}
                  text={emBuscaOuFiltro ? "Tente outra busca ou limpe os filtros." : "Ou importe de uma planilha já utilizada."}
                  action={
                    emBuscaOuFiltro ? (
                      <button
                        type="button"
                        className="btn cel-bt"
                        onClick={() => {
                          setF(VAZIO_FILTROS_ITENS);
                          setQ("");
                        }}
                      >
                        Limpar filtros
                      </button>
                    ) : can("itens.produtos.criar") ? (
                      <Link to="/itens/produtos/novo" className="btn primary cel-bt">
                        <Plus className="ic" />
                        Cadastrar produto
                      </Link>
                    ) : undefined
                  }
                />
              }
              linha={renderItemLista}
            />
          </>
        )}
      </Tela>

      <FiltroProdutosFolha
        aberta={filtrosAbertos}
        filtros={f}
        ordem={ordem}
        mostrarOrdem={!usandoGrupos}
        lojas={lojas.data ?? []}
        grupos={todosGrupos}
        tags={tagsProduto.data?.items ?? []}
        extras={extras.data ?? []}
        localizar={localizar}
        onFechar={() => setFiltrosAbertos(false)}
        onAplicar={(novoF, novaOrdem) => {
          setF(novoF);
          setOrdem(novaOrdem);
        }}
      />

      <FolhaDeAcoes aberta={maisAberto} titulo="Mais ações" onFechar={() => setMaisAberto(false)} acoes={acoesMais} />
      <FolhaDeAcoes aberta={loteAcoesAberto} titulo="Ações em lote" onFechar={() => setLoteAcoesAberto(false)} acoes={acoesLote} />

      <Folha aberta={loteGrupoAberto} titulo="Alterar grupo" onFechar={() => setLoteGrupoAberto(false)}>
        <ul className="cel-acoes">
          <li>
            <button
              type="button"
              onClick={() => {
                setLoteGrupoAberto(false);
                executarMassa({ acao: "trocar_grupo" });
              }}
            >
              <span>Sem grupo</span>
            </button>
          </li>
          {todosGrupos.map((g) => (
            <li key={g.id}>
              <button
                type="button"
                onClick={() => {
                  setLoteGrupoAberto(false);
                  executarMassa({ acao: "trocar_grupo", grupo_id: g.id });
                }}
              >
                <span>{nomeGrupo(g)}</span>
              </button>
            </li>
          ))}
        </ul>
      </Folha>

      <Folha aberta={loteTagsAberto} titulo="Tags" onFechar={() => setLoteTagsAberto(false)}>
        <MenuTagsLote ids={[...selecao.marcados]} fechar={() => setLoteTagsAberto(false)} aoFeito={selecao.sair} />
      </Folha>

      <Folha aberta={leitorAberto} titulo="Ler código de barras" onFechar={() => setLeitorAberto(false)}>
        <Leitor aoLer={(v) => void lerCodigo(v)} resultado={resLeitor === "Buscando código…" ? <Spinner /> : resLeitor} compacto={achadosLeitor.length > 0} />
        {achadosLeitor.length > 0 && (
          <ul className="it-cel-leitor-lista" aria-label="Produtos encontrados">
            {achadosLeitor.map((achado) => (
              <li key={`${achado.lido.item_id}:${achado.lido.embalagem_id ?? ""}`}>
                <button
                  type="button"
                  className="it-cel-leitor-item"
                  onClick={() => {
                    setLeitorAberto(false);
                    abrirDoLeitor(achado);
                  }}
                >
                  <span>
                    <b>{unirUnidade(achado.lido.nome)}</b>
                    <small className="mono">{achado.lido.codigo}</small>
                  </span>
                  <strong className="num">{brl(precoDoAchado(achado))}</strong>
                </button>
              </li>
            ))}
          </ul>
        )}
      </Folha>

      <ResumoProdutoFolha
        produtoId={resumoAberto?.id ?? null}
        variacaoInicial={resumoAberto?.variacaoId}
        previa={resumoAberto?.previa}
        aoVender={can(PERM_CAMPO) ? vender : undefined}
        onFechar={() => setResumoAberto(null)}
      />

      <AjustarProdutosModal open={ajusteProdutos} onClose={() => setAjusteProdutos(false)} ids={[...selecao.marcados]} aoFeito={selecao.sair} />
      <CatalogoModal open={catalogo} onClose={() => setCatalogo(false)} />
      <AjustarPrecosModal open={ajuste} onClose={() => setAjuste(false)} ids={selecao.marcados.size ? [...selecao.marcados] : undefined} />
      {confirmNode}
      {exportacaoNode}
    </div>
  );
}
