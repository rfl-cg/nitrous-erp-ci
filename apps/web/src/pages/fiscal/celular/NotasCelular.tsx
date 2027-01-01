// Notas de produto e do consumidor no celular (CEL-15A, desenho `notas`): a lista por dia com as rejeitadas no alto, a busca,
// as situações em pílulas, os filtros e a seleção com as ações em lote. Consulta, ações e permissões são as da lista do
// computador (`../Notas`); o que muda é o desenho.
import { DotsThreeVertical, DownloadSimple, Envelope, Export, FileCode, FileArchive, ListChecks, Plus, Printer, Prohibit, Receipt, SlidersHorizontal, Trash, WarningCircle, Certificate, PaperPlaneTilt } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { avisoPopupBloqueado, brl, contagem, digits, horaBR } from "../../../lib/format";
import { memoriaDoDia } from "../../../lib/memoria-do-dia";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useMe } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { somar } from "../../../ui/celular/grupos";
import { Linha, type Tom } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, porData, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { usePeriodoDaFolha, PERIODO_INCOMPLETO } from "../../../ui/celular/PeriodoDaFolha";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { Button, Field, Input, useConfirm, useToast } from "../../../ui/ui";
import { fraseAmbiente, periodoDoMes, seloNota, STATUS_NOTA, VazioPeriodo, type Modelo, type NotaResumo, type Periodo } from "../comum";
import { Contingencias } from "../Contingencias";
import { CartasModal, imprimirDanfe, InutilizarModal, ResultadoLote } from "../emissao";
import { SELO_CONTINGENCIA, useNotasLista, type FiltrosDaLista } from "../Notas";
import { ErroOpcoes } from "../../../ui/ErroCarregar";
import "./fiscal-celular.css";

/** O «voltar» da nota reencontra o período, a busca e os filtros; por pessoa, loja e modelo, e só com o app aberto. */
const memoria = memoriaDoDia<FiltrosDaLista>();

const TOM: Record<string, Tom> = { verde: "sucesso", amarelo: "aviso", laranja: "aviso", vermelho: "perigo" };
const INFORMACOES = [
  { valor: "pedido", rotulo: "Venda" },
  { valor: "natureza", rotulo: "Natureza da operação" },
  { valor: "tipo", rotulo: "Tipo" },
  { valor: "serie", rotulo: "Série" },
  { valor: "loja", rotulo: "Loja" },
] as const;
const VAZIOS = { numero: "", nome: "", documento: "" };

export default function NotasCelular({ modelo }: { modelo: Modelo }) {
  const me = useMe().data;
  if (!me) return null;
  const chave = `${me.user_id}:${me.loja_atual.id}:${modelo}`;
  return <Lista key={chave} modelo={modelo} chave={chave} />;
}

function Lista({ modelo, chave }: { modelo: Modelo; chave: string }) {
  const L = useNotasLista(modelo, memoria.lembrar(chave) ?? undefined);
  const { M, can, podeImp, nav, toast, periodo, setPeriodo, q, setQ, busca, sit, setSit, f, setF, sel, setSel, emissao, lojaId, inutilizacaoPronta, somenteHistorico, cartas, setCartas, lote, setLote, lojaInutilizacao, setLojaInutilizacao, cols, setCols, query, lista, itens, pacote, node } = L;
  useEffect(() => {
    memoria.guardar(chave, { periodo, q, sit, f });
  }, [chave, periodo, q, sit, f]);
  const k = `notas-cel:${modelo}:`;
  const [selecionando, setSelecionando] = useEstadoDaTela(`${k}selecionando`, false);
  const [filtrando, setFiltrando] = useEstadoDaTela(`${k}filtrando`, false);
  const [folha, setFolha] = useEstadoDaTela<"" | "mais" | "lote" | "informacoes">(`${k}folha`, "");
  const contingencia = useConfirm();
  const plural = M.plural;

  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));
  // as rejeitadas ficam fixadas no alto, no mesmo período e filtros da lista
  const fixar = !sit && !selecionando;
  const consultaRejeitadas = { ...query, situacao: "rejeitada" as const, page: 1, per_page: 3 };
  const rejeitadas = useQuery({
    queryKey: ["fiscal-notas", modelo, "no-alto", consultaRejeitadas],
    enabled: fixar,
    queryFn: () => api.call(api.client.GET(M.api as "/fiscal/nfe", { params: { query: consultaRejeitadas } })),
  });
  const noAlto = fixar ? (rejeitadas.data?.items ?? []) : [];
  const idsNoAlto = new Set(noAlto.map((r) => r.id));
  const naLista = itens.filter((r) => !idsNoAlto.has(r.id));

  const podeCriar = can("fiscal.notas.criar");
  const nova = () => void nav({ to: `${M.rota}/novo` });
  const abrir = (r: NotaResumo) => void nav({ to: `${M.rota}/$id`, params: { id: r.id }, state: { daLista: true } });
  const sair = () => (setSelecionando(false), setSel([]));
  const alternar = (id: string) => setSel(sel.includes(id) ? sel.filter((x) => x !== id) : [...sel, id]);
  const mostrar = (c: string) => (cols as string[]).includes(c) && (c !== "pedido" || modelo === 55);
  const filtrosAtivos = Object.values(f).filter(Boolean).length;

  const detalhes = (r: NotaResumo) => (
    <>
      <span className="fis-cel-l">{`nº ${r.numero} · ${horaBR(r.emissao)}`}</span>
      {mostrar("pedido") && r.pedido_numero && <span className="fis-cel-l">Venda {r.pedido_numero}</span>}
      {mostrar("natureza") && r.natureza_nome && <span className="fis-cel-l">{r.natureza_nome}</span>}
      {mostrar("tipo") && <span className="fis-cel-l">{r.tipo_operacao === 0 ? "Entrada" : "Saída"}</span>}
      {mostrar("serie") && <span className="fis-cel-l">Série {r.serie}</span>}
      {mostrar("loja") && <span className="fis-cel-l">{r.loja_nome}</span>}
      {r.status === "rejeitada" && r.motivo && <span className="fis-cel-l">{r.motivo}</span>}
      {r.simulado && <span className="pill-t">simulação</span>}
      {r.origem === "importada" && <span className="pill-t">importada</span>}
      {r.contingencia && <span className="pill-t" data-testid={`selo-svc-${r.numero}`}>{SELO_CONTINGENCIA[r.contingencia] ?? r.contingencia}</span>}
    </>
  );
  const nome = (r: NotaResumo) => r.destinatario_nome || (modelo === 65 ? "Consumidor" : "Sem destinatário");
  const linha = (r: NotaResumo) => {
    const s = seloNota(r);
    return (
      <Linha
        testid={`linha-nota-${modelo}`}
        titulo={nome(r)}
        secundaria={detalhes(r)}
        valor={brl(r.total)}
        situacao={{ texto: s.nome, tom: TOM[s.cor] ?? "neutro" }}
        href={`${M.rota}/${r.id}`}
        aoTocar={() => abrir(r)}
        selecao={selecionando ? { marcada: sel.includes(r.id), alternar: () => alternar(r.id) } : undefined}
        aoSegurar={() => (setSelecionando(true), setSel([r.id]))}
      />
    );
  };

  const podeSelecionar = (can("fiscal.notas.emitir|fiscal.notas.excluir|fiscal.notas.ver") || podeImp) && itens.length > 0;
  const acoesMais: (AcaoDaFolha | false)[] = [
    podeCriar && { rotulo: `Nova ${M.nome}`, icone: Plus, testid: `nova-${modelo}`, aoTocar: nova },
    podeSelecionar && { rotulo: "Selecionar", icone: ListChecks, testid: "selecionar-notas", aoTocar: () => (setSel([]), setSelecionando(true)) },
    { rotulo: "Informações da lista", icone: SlidersHorizontal, aoTocar: () => setFolha("informacoes") },
    podeCriar && { rotulo: "Importar XMLs", icone: FileCode, aoTocar: () => void nav({ to: "/fiscal/importar-xml" }) },
    modelo === 55 && { rotulo: "Cartas de correção", icone: Envelope, testid: "abrir-cartas", aoTocar: () => setCartas(true) },
    can("fiscal.notas.cancelar") && inutilizacaoPronta && {
      rotulo: somenteHistorico ? "Numerações inutilizadas" : "Inutilizar numeração",
      icone: Prohibit,
      testid: somenteHistorico ? "abrir-historico-inutilizacoes" : "abrir-inutilizar",
      aoTocar: () => setLojaInutilizacao(lojaId),
    },
    pacote.pode && { rotulo: "Pacote do contador", icone: FileArchive, testid: "abrir-pacote-contador-menu", aoTocar: pacote.abrir },
    can("fiscal.notas.exportar") && { rotulo: L.exportando ? "Exportando…" : "Exportar planilha", icone: Export, aoTocar: () => void L.exportar() },
    { rotulo: "Certificado digital", icone: Certificate, aoTocar: () => void nav({ to: "/fiscal/auxiliares" }) },
  ];

  // na seleção: emitir fica no pé; o resto (e excluir, por último) vai na folha
  const acoesLote: (AcaoDaFolha | false)[] = [
    podeImp && { rotulo: "Imprimir DANFEs", icone: Printer, aoTocar: () => imprimirDanfe(modelo, sel, avisoPopupBloqueado(toast)) },
    { rotulo: "Exportar XMLs", icone: FileCode, aoTocar: () => void L.xmlsSelecionados() },
    podeImp && { rotulo: "Exportar PDFs dos DANFE", icone: DownloadSimple, aoTocar: () => void L.pdfsSelecionados() },
    can("fiscal.notas.excluir") && { rotulo: `Excluir ${contagem(sel.length, "selecionada", "selecionadas")}`, icone: Trash, perigo: true, aoTocar: () => void L.excluir(sel) },
  ];
  const validas = (l: (AcaoDaFolha | false)[]) => l.filter((x): x is AcaoDaFolha => !!x);
  const emite = can("fiscal.notas.emitir");
  const n = sel.length;
  const somaMarcadas = somar(itens.filter((r) => sel.includes(r.id)), (r) => r.total);
  const rotuloTodos = lista.data && itens.length < lista.data.total ? `Selecionar ${itens.length} de ${lista.data.total}` : "Selecionar todas";

  const comFiltro = !!(busca || sit || filtrosAtivos);
  const vazio = (
    <VazioPeriodo
      periodo={periodo}
      ultimoEm={lista.data?.ultimo_em}
      oque={`registro de ${M.nome}`}
      artigo="o"
      onVer={setPeriodo}
      icon={<Receipt className="ic" />}
      acao={
        comFiltro ? (
          <button type="button" className="btn ghost" onClick={() => (setQ(""), setSit(""), setF(VAZIOS))}>
            Limpar filtros
          </button>
        ) : podeCriar ? (
          <button type="button" className="btn primary" onClick={nova}>
            <Plus className="ic" />
            Nova {M.nome}
          </button>
        ) : undefined
      }
    />
  );

  return (
    <div className="fis-cel fis-cel-lista">
      <Tela
        nome={`notas-${modelo}`}
        testid="notas-celular"
        topo={
          selecionando ? (
            <TopoSelecao titulo={`${n} ${n === 1 ? "selecionada" : "selecionadas"}`} aoFechar={sair} aoSelecionarTodos={() => setSel(sel.length === itens.length ? [] : itens.map((r) => r.id))} rotuloTodos={rotuloTodos} />
          ) : (
            <Topo titulo={modelo === 55 ? "Notas fiscais (NF-e)" : "Notas do consumidor (NFC-e)"} subtitulo={periodo.rotulo} aoTocarSubtitulo={() => setFiltrando(true)} acoes={[{ rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setFolha("mais") }]} />
          )
        }
        rodape={
          selecionando ? (
            <RodapeTarefa
              resumo={{ rotulo: contagem(n, "nota", "notas"), valor: brl(somaMarcadas) }}
              acao={{
                rotulo: emite ? "Emitir selecionadas" : "Mais ações",
                icone: emite ? PaperPlaneTilt : undefined,
                testid: emite ? "emitir-selecionadas" : "lote-acoes",
                aoTocar: emite ? L.emitirSelecionadas : () => setFolha("lote"),
                carregando: L.emitindo.length > 0,
                rotuloCarregando: "Enviando à Sefaz…",
                falta: n ? undefined : { texto: "Selecione uma nota", ir: () => undefined },
              }}
            >
              {emite && (
                <button type="button" className="cel-topo-bt" aria-label="Mais ações" aria-haspopup="dialog" data-testid="lote-acoes" onClick={() => setFolha("lote")}>
                  <DotsThreeVertical aria-hidden="true" weight="bold" />
                </button>
              )}
            </RodapeTarefa>
          ) : undefined
        }
      >
        {!selecionando && (
          <Contingencias
            key={modelo}
            modelo={modelo}
            confirmar={(numero, ambiente) => contingencia.confirm(`Transmitir a NFC-e nº ${numero}?`, `${fraseAmbiente(ambiente)} A nota é enviada à Sefaz agora.`, "Transmitir", false, "Cancelar", true)}
          />
        )}
        {!semRede && !selecionando && <BuscaCelular rotulo={`Buscar ${M.nome}`} valor={q} aoMudar={setQ} aoFiltrar={() => setFiltrando(true)} filtrosAtivos={filtrosAtivos} />}
        {!semRede && !selecionando && (
          <div className="fis-cel-pilulas">
            <Pilulas rotulo="Situação" opcoes={[{ valor: "", rotulo: "Todas" }, ...Object.entries(STATUS_NOTA).map(([valor, s]) => ({ valor, rotulo: s.nome }))]} valor={sit} aoEscolher={(v) => setSit(v === sit ? "" : v)} />
          </div>
        )}
        {semRede ? (
          <>
            <SemConexao detalhe="A lista de notas aparece quando a conexão voltar." />
            <Button type="button" className="cel-bt alto" onClick={() => void lista.refetch()}>
              Tentar novamente
            </Button>
          </>
        ) : (
          <>
            {fixar && <ErroOpcoes q={rejeitadas} oque="as notas rejeitadas" />}
            {noAlto.length > 0 && (
              <section className="cel-cartao fis-cel-rejeitadas" aria-label="Notas rejeitadas">
                {noAlto.map((r) => (
                  <button type="button" key={r.id} data-testid={`linha-nota-${modelo}`} onClick={() => abrir(r)}>
                    <WarningCircle aria-hidden="true" weight="fill" />
                    <span className="fis-cel-rej-texto">
                      <b>{nome(r)}</b>
                      <small>
                        nº {r.numero} · {r.motivo || "Rejeitada"}
                      </small>
                    </span>
                    <span className="fis-cel-rej-fim">
                      <strong className="num">{brl(r.total)}</strong>
                      <em>{r.editavel && can("fiscal.notas.editar") ? "Corrigir a nota" : "Ver a nota"}</em>
                    </span>
                  </button>
                ))}
                {(rejeitadas.data?.total ?? 0) > noAlto.length && (
                  <button type="button" className="fis-cel-rej-mais" onClick={() => setSit("rejeitada")}>
                    Ver as {rejeitadas.data?.total} notas rejeitadas
                  </button>
                )}
              </section>
            )}
            {!selecionando && itens.length > 0 && <TotalDaLista rotulo={`Total de ${contagem(lista.data?.total ?? 0, "nota", "notas")}`} valor={brl(lista.data?.soma)} />}
            <ListaCelular
              consulta={lista}
              oque="as notas"
              rotulo={plural}
              itens={naLista}
              chave={(r) => r.id}
              linha={linha}
              marca={(r) => `${selecionando}:${sel.includes(r.id)}:${cols.join()}`}
              grupos={porData((r: NotaResumo) => r.emissao.slice(0, 10))}
              paginacao={lista}
              vazio={itens.length === 0 ? vazio : null}
            />
          </>
        )}

        <FolhaDeAcoes aberta={folha === "mais"} onFechar={() => setFolha((x) => (x === "mais" ? "" : x))} acoes={validas(acoesMais)} />
        <FolhaDeAcoes aberta={folha === "lote"} onFechar={() => setFolha((x) => (x === "lote" ? "" : x))} acoes={validas(acoesLote)} />
        <Folha aberta={folha === "informacoes"} titulo="Informações da lista" onFechar={() => setFolha("")}>
          <div className="fis-cel-grupo">
            <span className="fis-cel-rotulo">Informações em cada linha</span>
            <Pilulas
              multipla
              rotulo="Informações da lista"
              opcoes={INFORMACOES.filter((i) => i.valor !== "pedido" || modelo === 55)}
              valor={INFORMACOES.map((i) => i.valor).filter(mostrar)}
              aoEscolher={(v) => setCols([...cols.filter((c) => !INFORMACOES.some((i) => i.valor === c)), ...v])}
            />
          </div>
        </Folha>
        {filtrando && <Filtros modelo={modelo} periodo={periodo} f={f} onFechar={() => setFiltrando(false)} aoAplicar={(p, novo) => (setPeriodo(p), setF(novo), setFiltrando(false))} />}
      </Tela>
      {emissao.painel}
      <InutilizarModal key={lojaId} modelo={modelo} lojaId={lojaId} somenteHistorico={somenteHistorico} open={lojaInutilizacao === lojaId && inutilizacaoPronta} onClose={() => setLojaInutilizacao(undefined)} onFeito={() => emissao.invalidar()} />
      <CartasModal open={cartas} onClose={() => setCartas(false)} />
      <ResultadoLote resultados={lote} onClose={() => (setLote(null), setSelecionando(false))} />
      {pacote.janela}
      {node}
      {contingencia.node}
    </div>
  );
}

/** Período e busca avançada, aplicados de uma vez. O rascunho fica no estado da tela (sobrevive ao giro). */
function Filtros({ modelo, periodo, f, onFechar, aoAplicar }: { modelo: Modelo; periodo: Periodo; f: typeof VAZIOS; onFechar: () => void; aoAplicar: (p: Periodo, f: typeof VAZIOS) => void }) {
  const toast = useToast();
  const [rascunho, setRascunho] = useEstadoDaTela<{ periodo: Periodo; f: typeof VAZIOS } | null>(`notas-cel:${modelo}:rascunho`, null);
  const r = rascunho ?? { periodo, f };
  const escolhido = usePeriodoDaFolha(r.periodo, (p) => setRascunho({ ...r, periodo: p }), "fis-cel");
  const fechar = () => (setRascunho(null), onFechar());
  const muda = (m: Partial<typeof VAZIOS>) => setRascunho({ ...r, f: { ...r.f, ...m } });
  const aplicar = () => {
    const datas = escolhido.digitado();
    if (datas === null) return toast(PERIODO_INCOMPLETO, "erro");
    setRascunho(null);
    aoAplicar(datas ?? r.periodo, r.f);
  };
  return (
    <FolhaDeFiltros
      aberta
      onFechar={fechar}
      onLimpar={() => {
        const mes = periodoDoMes();
        escolhido.limpar(mes);
        setRascunho({ periodo: mes, f: VAZIOS });
      }}
      onAplicar={aplicar}
    >
      <div className="fis-cel-filtros">
        {escolhido.bloco}
        <Field label="Número">
          <Input className="num" inputMode="numeric" value={r.f.numero} onChange={(e) => muda({ numero: digits(e.target.value) })} aria-label="Número" />
        </Field>
        <Field label="Razão social ou nome">
          <Input value={r.f.nome} onChange={(e) => muda({ nome: e.target.value })} aria-label="Razão social ou nome" />
        </Field>
        <Field label="CPF ou CNPJ">
          <Input value={r.f.documento} onChange={(e) => muda({ documento: e.target.value })} aria-label="CPF ou CNPJ" />
        </Field>
      </div>
    </FolhaDeFiltros>
  );
}
