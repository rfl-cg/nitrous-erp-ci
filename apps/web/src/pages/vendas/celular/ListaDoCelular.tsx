// Vendas e orçamentos no celular (CEL-06, desenhos `vendas` e `selecao`): a lista por data com o total de cada dia, a busca,
// as situações em pílulas, as visões salvas, a seleção com as ações em lote e o quadro. Consultas, ações e permissões são as
// da lista do computador (`../Lista.tsx`); o que muda é o desenho.
import { Columns, DotsThreeVertical, Export, FileXls, ListChecks, Plus, Receipt, Rows, ShoppingCart, SlidersHorizontal, Wrench } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useMemo, useState } from "react";
import { useAtalhosLista } from "../../../lib/atalhos";
import { useDebouncedValor } from "../../../lib/debounce";
import { doEndereco, periodoDoEndereco } from "../../../lib/filtro-endereco";
import { brl } from "../../../lib/format";
import { useCentros } from "../../../lib/listas-apoio";
import { memoriaDoDia } from "../../../lib/memoria-do-dia";
import { OQUE } from "../../../lib/nomes-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { usePrefLocal } from "../../../lib/prefs-local";
import { api, useCan, useMe, usePodeImprimir } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { somar } from "../../../ui/celular/grupos";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { useSelecao } from "../../../ui/celular/useSelecao";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { CarregarMais } from "../../../ui/ListaCartoes";
import { Button, Spinner } from "../../../ui/ui";
import { useAcoesDaLinha, useAcoesEmLote, useExportarPedidos } from "../acoesDaVenda";
import { dataBRd, ETAPA, useCanais, useMotivosPerda, useSituacoesPedido, VazioPeriodo, type Etapa } from "../comum";
import { COLUNAS_PADRAO, consultaDaLista, estadoDaVisao, estadoInicial, FILTROS_VAZIOS, filtrosAtivos, lojaDoFiltro, nomearEscolhidos, visaoDaLista, type EstadoDaLista } from "../filtrosDaLista";
import { JanelasDoLote } from "../JanelasDoPedido";
import { NotaCel, PreviaRapida, type AlvoPrevia } from "../ListaColunas";
import { useVisaoPedidos } from "../quadro-visao";
import { FiltroDoCelular } from "./FiltroDoCelular";
import "./vendas-celular.css";
import type { Schemas } from "@nitrous/api-client";

type Resumo = Schemas["PedidoResumo"];
const Quadro = lazy(() => import("../Quadro"));
const VisoesMenu = lazy(() => import("../../../ui/VisoesMenu"));

declare module "@tanstack/react-router" {
  interface HistoryState {
    /** O documento foi aberto pela lista do celular: a seta dele volta à mesma entrada do histórico. */
    daLista?: boolean;
  }
}

type Guardado = EstadoDaLista & { colsVisao: string[] | null };
// o «voltar» do documento reencontra o período, a busca e os filtros; por pessoa, loja e etapa, e só com o app aberto
const memoria = memoriaDoDia<Guardado>();

/** A cor da situação (escolhida nas configurações) nos cinco tons da linha do celular. */
const TOM: Record<string, Tom> = { azul: "info", verde: "sucesso", amarelo: "aviso", laranja: "aviso", vermelho: "perigo" };

/** O que «Informações da lista» liga e desliga: o resto a linha mostra sempre. */
const INFORMACOES = [
  { valor: "nfe", rotulo: "NF-e" },
  { valor: "entrega", rotulo: "Entrega" },
  { valor: "loja", rotulo: "Loja" },
];

export default function ListaDoCelular({ etapa }: { etapa: Etapa }) {
  const me = useMe().data;
  if (!me) return null;
  const chave = `${me.user_id}:${me.loja_atual.id}:${etapa}`;
  return <Lista key={chave} etapa={etapa} chave={chave} />;
}

function Lista({ etapa, chave }: { etapa: Etapa; chave: string }) {
  const E = ETAPA[etapa];
  const venda = etapa === "venda";
  const plural = E.plural.toLowerCase();
  const can = useCan();
  const podeImp = usePodeImprimir()(venda ? "vendas.vendas" : "vendas.orcamentos");
  const nav = useNavigate();
  const situacoes = useSituacoesPedido(etapa);
  const canais = useCanais();
  const motivos = useMotivosPerda();
  const centros = useCentros({ retry: false });
  const [visao, setVisao] = useVisaoPedidos(etapa);

  // o Início chega com ?de=&ate= e, se for o caso, &loja=: vale uma vez, e a visão padrão não passa por cima
  const [pedido] = useState(() => {
    const periodo = periodoDoEndereco();
    return periodo ? { periodo, loja: doEndereco("loja"), vendedor: doEndereco("vendedor") } : null;
  });
  const [restaurado] = useState(() => !!pedido || !!memoria.lembrar(chave));
  const [guardado, setEstado] = useState<Guardado>(() =>
    pedido
      ? { ...estadoInicial(), periodo: pedido.periodo, f: { ...FILTROS_VAZIOS, loja_id: pedido.loja, vendedor_id: pedido.vendedor }, colsVisao: null }
      : (memoria.lembrar(chave) ?? { ...estadoInicial(), colsVisao: null }),
  );
  useEffect(() => memoria.guardar(chave, guardado), [chave, guardado]);
  const lojas = useMe().data?.lojas.length ?? 0;
  const estado = { ...guardado, f: lojaDoFiltro(guardado.f, lojas) };
  // eslint-disable-next-line react-hooks/exhaustive-deps -- só ao abrir: o pedido do endereço vale uma vez
  useEffect(() => { if (pedido) void nav({ to: E.rota, search: {} as never, replace: true }); }, []);
  const muda = (m: Partial<Guardado>) => setEstado((e) => ({ ...e, ...m }));

  // as informações escolhidas são as mesmas do computador; as de uma visão salva ficam à parte e não as sobrescrevem
  const [colsPessoais, setColsPessoais] = usePrefLocal<string[]>(`colunas-${etapa}`, COLUNAS_PADRAO, (v): v is string[] => Array.isArray(v));
  const cols = estado.colsVisao ?? colsPessoais;
  const setCols = (v: string[]) => (estado.colsVisao ? muda({ colsVisao: v }) : setColsPessoais(v));
  // com «Todas as lojas» cada número é de uma loja (a numeração se repete entre elas): a loja aparece sempre na linha
  const todasAsLojas = estado.f.loja_id === "todas";
  const mostrar = (c: string) => (cols.includes(c) || (c === "loja" && todasAsLojas)) && (c !== "nfe" || venda);

  const busca = useDebouncedValor(estado.q, 250);
  const query = consultaDaLista(estado, busca);
  const consulta = { ...query, colunas: visao === "lista" && mostrar("nfe") ? "nfe" : undefined };
  const lista = useListaPaginada([E.api, consulta], (page, per_page) => api.call(api.client.GET(E.api as "/vendas", { params: { query: { ...consulta, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  const selecao = useSelecao();
  const marcados = useMemo(() => [...selecao.marcados], [selecao.marcados]);
  const acoes = useAcoesEmLote(etapa, marcados, selecao.sair);
  const daLinha = useAcoesDaLinha(etapa, acoes.confirm);
  const { exportar, exportando } = useExportarPedidos(etapa, query);

  const [folha, setFolha] = useState<"" | "mais" | "filtros" | "informacoes" | "lote">("");
  const [previa, setPrevia] = useState<AlvoPrevia | null>(null);
  const fechar = () => setFolha("");

  const podeCriar = can(`${E.perm}.criar`);
  const novo = () => void nav({ to: `${E.rota}/novo` });
  const rotuloNovo = venda ? "Nova venda" : "Novo orçamento";
  useAtalhosLista({ novo: podeCriar ? novo : undefined });

  const captarVisao = () => visaoDaLista(estado, cols);
  const aplicarVisao = (v: { filtros: Record<string, string>; colunas: string[] } | null) => {
    const g = estadoDaVisao(v?.filtros ?? {});
    muda({ ...g, colsVisao: v?.colunas.length ? v.colunas : null });
    nomearEscolhidos(g, (campo, id, nome) => setEstado((x) => (x[campo]?.id === id ? { ...x, [campo]: { id, nome } } : x)));
  };

  const ativos = filtrosAtivos(estado);
  const comFiltro = !!(busca || estado.sit || ativos);
  const limpar = () => muda({ ...estadoInicial(), periodo: estado.periodo, colsVisao: null });
  const vazio = (
    <VazioPeriodo
      periodo={estado.periodo}
      ultimoEm={lista.data?.ultimo_em}
      oque={E.nome}
      artigo={E.artigo}
      onVer={(periodo) => muda({ periodo })}
      icon={venda ? <ShoppingCart className="ic" /> : <Receipt className="ic" />}
      acao={
        comFiltro ? (
          <button type="button" className="btn ghost" onClick={limpar}>
            Limpar filtros
          </button>
        ) : podeCriar ? (
          <button type="button" className="btn primary" onClick={novo}>
            <Plus className="ic" />
            {rotuloNovo}
          </button>
        ) : undefined
      }
    />
  );

  const podeSelecionar = (can(`${E.perm}.editar|${E.perm}.criar|${E.perm}.excluir`) || podeImp || (venda && can("fiscal.notas.criar|fiscal.nfse.criar"))) && visao === "lista" && itens.length > 0;
  const linha = (r: Resumo) => (
    <Linha
      testid={`linha-${etapa}`}
      titulo={r.cliente_nome || "Consumidor"}
      secundaria={<Detalhes r={r} etapa={etapa} mostrar={mostrar} />}
      valor={brl(r.total)}
      situacao={{ texto: r.situacao.nome, tom: TOM[r.situacao.cor] ?? "neutro" }}
      href={`${E.rota}/${r.id}`}
      aoTocar={() => void nav({ to: `${E.rota}/$id`, params: { id: r.id }, state: { daLista: true } })}
      selecao={selecao.daLinha(r.id)}
      aoSegurar={() => setPrevia({ id: r.id, numero: r.numero, el: null, teclado: false })}
    />
  );

  const acoesMais: AcaoDaFolha[] = [
    ...(podeCriar ? [{ rotulo: rotuloNovo, icone: Plus, aoTocar: novo }] : []),
    ...(venda && podeCriar ? [{ rotulo: "Venda de serviço", icone: Wrench, aoTocar: () => void nav({ to: "/vendas/novo-servico" }) }] : []),
    ...(podeSelecionar ? [{ rotulo: "Selecionar", icone: ListChecks, aoTocar: () => selecao.entrar() }] : []),
    visao === "lista" ? { rotulo: "Ver quadro", icone: Columns, aoTocar: () => setVisao("quadro") } : { rotulo: "Ver lista", icone: Rows, aoTocar: () => setVisao("lista") },
    ...(visao === "lista" ? [{ rotulo: "Informações da lista", icone: SlidersHorizontal, aoTocar: () => setFolha("informacoes") }] : []),
    ...(acoes.verLote ? [acoes.verLote] : []),
    ...(can(`${E.perm}.exportar`) ? [{ rotulo: exportando ? "Exportando…" : "Exportar planilha", icone: Export, aoTocar: () => void exportar() }] : []),
    ...(can(`${E.perm}.importar`) ? [{ rotulo: "Importar planilha", icone: FileXls, aoTocar: () => void nav({ to: `${E.rota}/importar` }) }] : []),
  ];

  // na seleção: a primeira ação em lote que a pessoa pode fica preenchida; o resto (e excluir, por último) vai na folha
  const [principal, ...demais] = acoes.marcados.map((a) => (a.id === "emails" ? { ...a, aoTocar: () => void enviarEmails() } : a));
  const acoesLote = [...demais, ...(acoes.verLote ? [acoes.verLote] : []), ...(acoes.excluirMarcados ? [acoes.excluirMarcados] : [])];
  const n = marcados.length;
  const marcadas = venda ? (n === 1 ? "selecionada" : "selecionadas") : n === 1 ? "selecionado" : "selecionados";
  // e-mail é real e não se desfaz: no celular pergunta antes, e o botão da pergunta espera o toque assentar
  const enviarEmails = async () => {
    const quantos = `${n} ${n === 1 ? E.nome : plural}`;
    if (await acoes.confirm(`Enviar e-mails de ${quantos}?`, `O cliente de cada ${E.nome} recebe o e-mail agora. O envio não pode ser desfeito.`, "Enviar e-mails", false, "Cancelar", true)) await acoes.enviar(marcados, selecao.sair);
  };
  // com mais de um carregado que o total diz, «todas» enganaria
  const rotuloTodos = lista.data && itens.length < lista.data.total ? `Selecionar ${itens.length} de ${lista.data.total}` : venda ? "Selecionar todas" : "Selecionar todos";
  const somaMarcados = somar(itens.filter((r) => selecao.marcados.has(r.id)), (r) => r.total);

  const situacoesDoPeriodo = lista.data?.situacoes ?? [];
  const sitSelecionada = estado.sit && !situacoesDoPeriodo.some((s) => s.situacao_id === estado.sit) ? situacoes.data?.find((s) => s.id === estado.sit) : undefined;
  const pilulas = [
    { valor: "", rotulo: "Todas" },
    ...situacoesDoPeriodo.map((s) => ({ valor: s.situacao_id, rotulo: s.nome, quantidade: s.quantidade })),
    ...(sitSelecionada ? [{ valor: sitSelecionada.id, rotulo: sitSelecionada.nome, quantidade: 0 }] : []),
  ];

  return (
    <div className="vd-cel">
      <Tela
        nome={etapa === "venda" ? "vendas" : "orcamentos"}
        testid="lista-celular"
        topo={
          selecao.ativa ? (
            <TopoSelecao titulo={`${n} ${marcadas}`} aoFechar={selecao.sair} aoSelecionarTodos={() => selecao.alternarTodos(itens.map((r) => r.id))} rotuloTodos={rotuloTodos} />
          ) : (
            <Topo titulo={E.plural} subtitulo={[estado.periodo.rotulo, todasAsLojas && "Todas as lojas"].filter(Boolean).join(" · ")} aoTocarSubtitulo={() => setFolha("filtros")} acoes={[{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") }]} />
          )
        }
        rodape={
          selecao.ativa ? (
            <RodapeTarefa
              resumo={{ rotulo: `${n} ${n === 1 ? E.nome : plural}`, valor: brl(somaMarcados) }}
              acao={{
                rotulo: principal?.rotulo ?? "Mais ações",
                icone: principal?.icone,
                aoTocar: principal?.aoTocar ?? (() => setFolha("lote")),
                carregando: acoes.enviando,
                rotuloCarregando: principal?.ocupado,
                falta: n ? undefined : { texto: `Selecione ${venda ? "uma venda" : "um orçamento"}`, ir: () => undefined },
              }}
            >
              {principal && acoesLote.length > 0 && (
                <button type="button" className="cel-topo-bt" aria-label="Mais ações" aria-haspopup="dialog" data-testid="lote-acoes" onClick={() => setFolha("lote")}>
                  <DotsThreeVertical aria-hidden="true" weight="bold" />
                </button>
              )}
            </RodapeTarefa>
          ) : undefined
        }
      >
        {!semRede && !selecao.ativa && <BuscaCelular rotulo="Cliente, CPF/CNPJ ou número" valor={estado.q} aoMudar={(q) => muda({ q })} aoFiltrar={() => setFolha("filtros")} filtrosAtivos={ativos + (estado.sit ? 1 : 0)} />}
        {/* na seleção e sem conexão a linha só some da vista: remontado, o menu poria a visão padrão por cima dos filtros da pessoa */}
        <div className="vd-pilulas" hidden={semRede || selecao.ativa}>
          {visao === "lista" && <Pilulas rotulo="Situação" opcoes={pilulas} valor={estado.sit} aoEscolher={(sit) => muda({ sit: sit === estado.sit ? "" : sit })} />}
          <Suspense fallback={null}>
            <VisoesMenu key={etapa} tela={venda ? "vendas" : "orcamentos"} captar={captarVisao} aplicar={aplicarVisao} retomada={restaurado ? { id: null } : undefined} />
          </Suspense>
        </div>
        {semRede ? (
          <>
            <SemConexao detalhe={`A lista de ${plural} aparece quando a conexão voltar.`} />
            <Button type="button" className="cel-bt alto" onClick={() => void lista.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : (
          <>
            <ErroApoio consultas={[[situacoes, OQUE.situacoes], [canais, OQUE.canais], ...(venda ? [] : [[motivos, OQUE.motivosPerda] as const]), [centros, OQUE.centros]]} />
            {!selecao.ativa && itens.length > 0 && <TotalDaLista rotulo={`Total de ${lista.data?.total} ${lista.data?.total === 1 ? E.nome : plural}`} valor={brl(lista.data?.soma)} />}
            {visao === "quadro" ? (
              <CorpoDaLista q={lista} oque={`${E.artigo}s ${plural}`} vazio={itens.length === 0 ? vazio : null}>
                <Suspense fallback={<Spinner />}>
                  <Quadro etapa={etapa} mostrarLoja={todasAsLojas} itens={itens} total={lista.data?.total ?? itens.length} situacoes={situacoes.data ?? []} sitFiltro={estado.sit} trocar={daLinha.trocar} podeEditar={can(`${E.perm}.editar`)} />
                </Suspense>
                <CarregarMais lista={lista} avisarCorte={false} />
              </CorpoDaLista>
            ) : (
              <ListaCelular
                consulta={lista}
                oque={`${E.artigo}s ${plural}`}
                rotulo={E.plural}
                itens={itens}
                chave={(r) => r.id}
                linha={linha}
                marca={(r) => `${selecao.ativa}:${selecao.marcados.has(r.id)}:${todasAsLojas}:${cols.join()}`}
                grupos={porData(
                  (r: Resumo) => r.data.slice(0, 10),
                  (r) => r.total,
                )}
                paginacao={lista}
                vazio={vazio}
              />
            )}
          </>
        )}

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={() => setFolha((x) => (x === "mais" ? "" : x))} acoes={acoesMais} />
        <FolhaDeAcoes aberta={folha === "lote"} onFechar={() => setFolha((x) => (x === "lote" ? "" : x))} acoes={acoesLote} />
        <Folha aberta={folha === "informacoes"} titulo="Informações da lista" onFechar={fechar}>
          <div className="vd-grupo">
            <span className="vd-rotulo">Também mostrar em cada linha</span>
            <Pilulas multipla rotulo="Informações da lista" opcoes={INFORMACOES.filter((i) => i.valor !== "nfe" || venda)} valor={INFORMACOES.map((i) => i.valor).filter(mostrar)} aoEscolher={(v) => setCols([...cols.filter((c) => !INFORMACOES.some((i) => i.valor === c)), ...v])} />
          </div>
        </Folha>
        {folha === "filtros" && <FiltroDoCelular etapa={etapa} estado={estado} colunas={cols} onFechar={fechar} aoAplicar={(e) => (muda(e), fechar())} />}
        <PreviaRapida etapa={etapa} alvo={previa} onClose={() => setPrevia(null)} aoSelecionar={podeSelecionar && !selecao.ativa ? selecao.entrar : undefined} daLista />
        {acoes.node}
        <JanelasDoLote assinaturas={acoes.assinaturas} fecharAssinaturas={acoes.fecharAssinaturas} lote={acoes.lote} fecharLote={acoes.fecharLote} aoCriarLote={acoes.aoCriarLote} />
      </Tela>
    </div>
  );
}

/** A segunda linha: número e vendedor, o que a pessoa pediu para ver e as marcas do documento. */
function Detalhes({ r, etapa, mostrar }: { r: Resumo; etapa: Etapa; mostrar: (c: string) => boolean }) {
  return (
    <>
      <span className="vd-l">{[`nº ${r.numero}`, r.vendedor_nome].filter(Boolean).join(" · ")}</span>
      {r.cliente_fantasia && r.cliente_fantasia !== r.cliente_nome && <span className="vd-l">{r.cliente_fantasia}</span>}
      {mostrar("entrega") && r.prazo_entrega && <span className="vd-l">Entrega {dataBRd(r.prazo_entrega)}</span>}
      {mostrar("loja") && <span className="vd-l">{r.loja_nome}</span>}
      {mostrar("nfe") && !!r.notas?.length && (
        <span className="vd-l">
          <NotaCel notas={r.notas} podeVer={false} />
        </span>
      )}
      {r.importado && <span className="pill-t" data-testid="selo-importado">importado</span>}
      {etapa === "orcamento" && r.etapa === "venda" && <span className="conv">→ venda {r.numero_venda}</span>}
      {r.aguardando_aprovacao && <span className="pill-t">Em aprovação</span>}
      {r.assinatura_pendente && <span className="pill-t" data-testid="selo-assinatura">Aguardando assinatura</span>}
      {etapa === "orcamento" && r.vencido && <span className="pill-t vencido" data-testid="selo-vencido">Vencido</span>}
      {r.tipo === "servico" && etapa === "venda" && <span className="pill-t">serviço</span>}
    </>
  );
}
