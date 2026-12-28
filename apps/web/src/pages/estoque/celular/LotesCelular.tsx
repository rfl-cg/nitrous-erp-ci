// Lotes e validade no celular (CEL-12, desenho `lotes.webp` + `selecao.webp`):
// vencidos e próximos do vencimento primeiro, busca com leitor de código, rastreio do lote,
// etiquetas (individual ou seleção múltipla com impressão/compartilhamento) e baixa como perda.
import { CheckCircle, DotsThreeVertical, Export, Funnel, ListChecks, MagnifyingGlass, Printer, Trash, TreeStructure } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useId, useState } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../../lib/csv";
import { useDebouncedValor } from "../../../lib/debounce";
import { msgErroSimples } from "../../../lib/erro";
import { doEndereco } from "../../../lib/filtro-endereco";
import { brl, digits } from "../../../lib/format";
import { useLojas } from "../../../lib/listas-apoio";
import { OQUE } from "../../../lib/nomes-apoio";
import { comUnidade, parseNum, qtd, virgula } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { api, useCan, useMe, usePodeImprimir } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha, FolhaDeAcoes, FolhaDeFiltros, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, TopoSelecao } from "../../../ui/celular/Topo";
import { useSelecao } from "../../../ui/celular/useSelecao";
import { ErroApoio, ErroOpcoes } from "../../../ui/ErroCarregar";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Empty, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { useExportarCsv } from "../../../ui/useExportarCsv";
import { nomeGrupo, useGrupos, useTabelas } from "../../itens/comum";
import { Impressao, type Dados } from "../../itens/etiquetaImpressao";
import { dataBRd } from "../comum";
import { EtiquetarLote } from "../EtiquetarLote";
import { prazoLote, SeloLote, type LoteSaldo } from "../loteComum";
import { BuscarLoteRastreio, RastreioLote } from "../LoteRastreio";
import { EstadoSemConexao, FolhaLeitorCodigo } from "./comum-celular";
import "./estoque-celular.css";

const MAX_ETIQUETAS = 500;

export default function LotesCelular() {
  const can = useCan();
  const me = useMe();
  const lojas = useLojas();
  const grupos = useGrupos();
  const qc = useQueryClient();
  const toast = useToast();
  const selecao = useSelecao();

  const [prazo, setPrazo] = useState("60");
  const [lojaId, setLojaId] = useState(() => doEndereco("loja_id") || doEndereco("loja"));
  const [grupoId, setGrupoId] = useState(() => doEndereco("grupo_id"));
  const [situacao, setSituacao] = useState(() => {
    const s = doEndereco("situacao");
    return s === "vencido" || s === "vence_logo" || s === "ok" || s === "sem_validade" ? s : "";
  });
  const [busca, setBusca] = useState(() => doEndereco("q"));
  const q = useDebouncedValor(busca.trim(), 250);

  const [filtrosAbertos, setFiltrosAbertos] = useState(false);
  const [maisAberto, setMaisAberto] = useState(false);
  const [leitorAberto, setLeitorAberto] = useState(false);
  const [loteMenu, setLoteMenu] = useState<LoteSaldo | null>(null);
  const [baixa, setBaixa] = useState<LoteSaldo | null>(null);
  const [etiquetar, setEtiquetar] = useState<LoteSaldo | null>(null);
  const [etiquetarVarios, setEtiquetarVarios] = useState<LoteSaldo[] | null>(null);
  const [rastreio, setRastreio] = useState<string | null>(null);
  const [buscandoLote, setBuscandoLote] = useState(false);

  const idPrazo = useId();
  const idLoja = useId();
  const idGrupo = useId();
  const idSit = useId();

  const loja = lojaId || me.data?.loja_atual?.id || "";
  const query = {
    loja_id: loja || undefined,
    grupo_id: grupoId || undefined,
    q: q || undefined,
    situacao: (situacao || undefined) as "vencido" | undefined,
    prazo_dias: Number(prazo),
  };

  const lista = useListaPaginada(
    ["lotes-vencer-cel", query],
    (page, per_page) => api.call(api.client.GET("/lotes-estoque", { params: { query: { ...query, page, per_page } } })),
    { enabled: !!loja },
  );

  const itens = lista.data?.items ?? [];
  const r = lista.data?.resumo;
  const total = lista.data?.total ?? 0;
  const custos = r?.valor_em_risco !== "" && r?.valor_em_risco !== undefined;
  const filtrando = !!(situacao || grupoId || q) || prazo !== "-1";
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  const { exportar, exportando } = useExportarCsv(async () => {
    const todos = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/lotes-estoque", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["Lote", "Produto", "Código", "Validade", "Situação", "Saldo", ...(custos ? ["Valor"] : [])]].concat(
      todos.map((l) => [l.codigo, l.item_nome, l.item_codigo, l.validade, l.situacao, l.saldo, ...(custos ? [l.valor] : [])]),
    );
    salvarCsv(linhas, "lotes-a-vencer.csv", { quebra: "\n" });
  }, "Não foi possível exportar os lotes.");

  // Pílula ativa conforme desenho `lotes.webp`
  const pilulaAtiva =
    situacao === "vencido" ? "vencidos" : prazo === "30" && !situacao ? "30" : prazo === "-1" && !situacao ? "todos" : "60";

  const filtrosAtivos = (lojaId ? 1 : 0) + (grupoId ? 1 : 0) + (situacao && situacao !== "vencido" ? 1 : 0);
  const nomeLojaAtual = (lojas.data ?? []).find((l) => l.id === loja)?.nome ?? me.data?.loja_atual?.nome ?? "";

  const acoesMais: AcaoDaFolha[] = [
    { rotulo: "Rastrear lote", icone: TreeStructure, aoTocar: () => setBuscandoLote(true) },
    ...(can("itens.produtos.ver") && itens.length > 0
      ? [{ rotulo: "Selecionar para etiquetar", icone: ListChecks, aoTocar: () => selecao.entrar(itens[0]!.id) }]
      : []),
    { rotulo: "Filtrar lotes", icone: Funnel, aoTocar: () => setFiltrosAbertos(true) },
    ...(total > 0 ? [{ rotulo: exportando ? "Exportando…" : "Exportar CSV", icone: Export, aoTocar: () => void exportar() }] : []),
  ];

  const selecionados = itens.filter((l) => selecao.marcados.has(l.id));
  const quantos = selecao.marcados.size;
  const idsCarregados = itens.map((l) => l.id);

  return (
    <div className="est-cel">
      <Tela
        nome="estoque-lotes"
        topo={
          selecao.ativa ? (
            <TopoSelecao
              titulo={`${quantos} ${quantos === 1 ? "lote selecionado" : "lotes selecionados"}`}
              aoFechar={selecao.sair}
              aoSelecionarTodos={() => selecao.alternarTodos(idsCarregados)}
              rotuloTodos={quantos === idsCarregados.length ? "Desmarcar todos" : "Selecionar todos"}
            />
          ) : (
            <Topo
              titulo="Lotes e validade"
              subtitulo={nomeLojaAtual}
              aoTocarSubtitulo={(lojas.data ?? []).length > 1 ? () => setFiltrosAbertos(true) : undefined}
              aoVoltar={() => window.history.back()}
              acoes={[
                total > 0 ? { rotulo: "Exportar lotes", icone: Export, aoTocar: () => void exportar() } : undefined,
                { rotulo: "Mais ações", icone: DotsThreeVertical, abre: "dialog", aoTocar: () => setMaisAberto(true) },
              ]}
            />
          )
        }
        rodape={
          selecao.ativa ? (
            <RodapeTarefa
              resumo={{
                rotulo: `${quantos} ${quantos === 1 ? "lote" : "lotes"}`,
                valor: "Etiquetas",
              }}
              acao={{
                rotulo: "Etiquetar selecionados",
                icone: Printer,
                desabilitado: selecionados.length === 0,
                aoTocar: () => {
                  if (selecionados.length === 1) setEtiquetar(selecionados[0]!);
                  else if (selecionados.length > 1) setEtiquetarVarios(selecionados);
                },
                testid: "etiquetar-lotes-selecionados",
              }}
            />
          ) : undefined
        }
      >
        <ErroApoio consultas={[[lojas, OQUE.lojas], [grupos, OQUE.grupos]]} />

        {!selecao.ativa && (
          <>
            <BuscaCelular
              rotulo="Produto ou lote"
              valor={busca}
              aoMudar={setBusca}
              aoLerCodigo={() => setLeitorAberto(true)}
              aoFiltrar={() => setFiltrosAbertos(true)}
              filtrosAtivos={filtrosAtivos}
            />
            <div className="est-pilulas">
              <Pilulas
                rotulo="Validade dos lotes"
                valor={pilulaAtiva}
                aoEscolher={(v) => {
                  if (v === "30") {
                    setPrazo("30");
                    setSituacao("");
                  } else if (v === "60") {
                    setPrazo("60");
                    setSituacao("");
                  } else if (v === "vencidos") {
                    setPrazo("-1");
                    setSituacao("vencido");
                  } else {
                    setPrazo("-1");
                    setSituacao("");
                  }
                }}
                opcoes={[
                  { valor: "30", rotulo: "Vencem em 30 dias" },
                  { valor: "60", rotulo: "Até 60 dias" },
                  { valor: "vencidos", rotulo: "Vencidos" },
                  { valor: "todos", rotulo: "Todos" },
                ]}
              />
            </div>
          </>
        )}

        {r && r.controlam_lote > 0 && !selecao.ativa && (
          <div className="est-kpis" data-testid="resumo-lotes">
            <div className="est-kpi" data-tom={r.vencidos > 0 ? "perigo" : undefined}>
              <span>Vencidos</span>
              <strong>
                {r.vencidos} {r.vencidos === 1 ? "lote" : "lotes"}
              </strong>
              <small>{custos ? `${brl(r.vencidos_valor)} em estoque` : `${qtd(r.vencidos_qtd)} un.`}</small>
            </div>
            <div className="est-kpi" data-tom={r.vencem_30 > 0 ? "aviso" : undefined}>
              <span>Vencem em 30 dias</span>
              <strong>
                {r.vencem_30} {r.vencem_30 === 1 ? "lote" : "lotes"}
              </strong>
              <small>
                {qtd(r.vencem_30_qtd)} un.{custos && ` · ${brl(r.vencem_30_valor)}`}
              </small>
            </div>
            <div className="est-kpi">
              <span>Vencem em 60 dias</span>
              <strong>
                {r.vencem_60} {r.vencem_60 === 1 ? "lote" : "lotes"}
              </strong>
              <small>
                {qtd(r.vencem_60_qtd)} un.{custos && ` · ${brl(r.vencem_60_valor)}`}
              </small>
            </div>
            {custos && (
              <div className="est-kpi" data-tom="perigo">
                <span>Valor em risco</span>
                <strong>{brl(r.valor_em_risco)}</strong>
                <small>vencidos e até 60 dias</small>
              </div>
            )}
          </div>
        )}

        {semRede ? (
          <EstadoSemConexao aoTentar={() => void lista.refetch()} />
        ) : r && r.controlam_lote === 0 ? (
          <Empty
            icon={<MagnifyingGlass className="ic" />}
            title="Nenhum lote controlado"
            text="Ative «Controlar lote e validade» na ficha de um produto para acompanhar vencimentos aqui."
            action={
              can("itens.produtos.ver") && (
                <Link to="/itens/produtos" className="btn primary">
                  Ver produtos
                </Link>
              )
            }
          />
        ) : (
          <ListaCelular
            consulta={lista}
            oque="os lotes"
            rotulo="Lotes e validade"
            itens={itens}
            chave={(l) => l.id}
            paginacao={lista}
            classeDaLista="lp-lista"
            marca={(l) => selecao.daLinha(l.id)?.marcada}
            vazio={
              <Empty
                icon={<CheckCircle className="ic" />}
                title={filtrando ? "Nenhum lote nesse recorte" : "Nenhum lote com saldo"}
                text={filtrando ? "Amplie o prazo ou limpe os filtros para ver mais lotes." : "As entradas com lote e validade aparecem aqui."}
              />
            }
            linha={(l) => {
              const sel = selecao.daLinha(l.id);
              const tomPrazo = l.situacao === "vencido" ? "perigo" : l.situacao === "vence_logo" ? "aviso" : undefined;
              return (
                <li className="lp" data-testid="lote-vencer">
                  {sel ? (
                    <label className="est-linha-bt">
                      <span className="est-check-wrap">
                        <input
                          type="checkbox"
                          className="est-check"
                          checked={sel.marcada}
                          onChange={sel.alternar}
                          aria-label={`Selecionar lote ${l.codigo} de ${l.item_nome}`}
                        />
                      </span>
                      <LinhaProduto
                        como="div"
                        foto={l.foto_id}
                        nome={l.item_nome}
                        secundaria={juntar(`Lote ${l.codigo}`, <SeloLote situacao={l.situacao} />)}
                        colunas={[
                          { titulo: "Quantidade", valor: comUnidade(qtd(l.saldo), l.unidade) },
                          { titulo: "Validade", valor: l.validade ? dataBRd(l.validade) : "—" },
                          { titulo: "Prazo", valor: prazoLote(l.dias_para_vencer), tom: tomPrazo },
                        ]}
                      />
                    </label>
                  ) : (
                    <button type="button" className="est-linha-bt" onClick={() => setLoteMenu(l)}>
                      <LinhaProduto
                        como="div"
                        foto={l.foto_id}
                        nome={l.item_nome}
                        secundaria={juntar(`Lote ${l.codigo}`, <SeloLote situacao={l.situacao} />)}
                        colunas={[
                          { titulo: "Quantidade", valor: comUnidade(qtd(l.saldo), l.unidade) },
                          { titulo: "Validade", valor: l.validade ? dataBRd(l.validade) : "—" },
                          { titulo: "Prazo", valor: prazoLote(l.dias_para_vencer), tom: tomPrazo },
                        ]}
                      />
                    </button>
                  )}
                </li>
              );
            }}
          />
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      <FolhaLeitorCodigo aberta={leitorAberto} aoFechar={() => setLeitorAberto(false)} aoLer={(c) => setBusca(c)} />

      {/* Ações do lote tocado */}
      <FolhaDeAcoes
        aberta={!!loteMenu}
        titulo={loteMenu ? `Lote ${loteMenu.codigo} · ${loteMenu.item_nome}` : "Ações do lote"}
        onFechar={() => setLoteMenu(null)}
        acoes={
          loteMenu
            ? [
                { rotulo: "Rastrear lote", icone: TreeStructure, aoTocar: () => setRastreio(loteMenu.id) },
                ...(can("itens.produtos.ver")
                  ? [{ rotulo: "Etiquetar lote", icone: Printer, aoTocar: () => setEtiquetar(loteMenu) }]
                  : []),
                ...(can("estoque.ajustes.criar")
                  ? [{ rotulo: "Registrar baixa como perda", icone: Trash, perigo: true, aoTocar: () => setBaixa(loteMenu) }]
                  : []),
              ]
            : []
        }
      />

      <FolhaDeFiltros
        aberta={filtrosAbertos}
        titulo="Filtrar lotes"
        onFechar={() => setFiltrosAbertos(false)}
        onLimpar={() => {
          setPrazo("60");
          setLojaId("");
          setGrupoId("");
          setSituacao("");
          setBusca("");
        }}
        onAplicar={() => setFiltrosAbertos(false)}
        rotuloAplicar="Aplicar filtros"
      >
        <div className="est-filtros">
          <div className="est-campo">
            <label htmlFor={idPrazo}>Prazo</label>
            <select id={idPrazo} value={prazo} onChange={(e) => setPrazo(e.target.value)}>
              <option value="30">Até 30 dias</option>
              <option value="60">Até 60 dias</option>
              <option value="90">Até 90 dias</option>
              <option value="-1">Todos os lotes</option>
            </select>
          </div>
          {(lojas.data ?? []).length > 1 && (
            <div className="est-campo">
              <label htmlFor={idLoja}>Loja</label>
              <select id={idLoja} value={lojaId} onChange={(e) => setLojaId(e.target.value)}>
                <option value="">Loja atual</option>
                {(lojas.data ?? []).map((l) => (
                  <option key={l.id} value={l.id}>
                    {l.nome}
                  </option>
                ))}
              </select>
            </div>
          )}
          <div className="est-campo">
            <label htmlFor={idGrupo}>Categoria</label>
            <select id={idGrupo} value={grupoId} onChange={(e) => setGrupoId(e.target.value)}>
              <option value="">Todas</option>
              {(grupos.data ?? []).map((g) => (
                <option key={g.id} value={g.id}>
                  {nomeGrupo(g)}
                </option>
              ))}
            </select>
          </div>
          <div className="est-campo">
            <label htmlFor={idSit}>Situação</label>
            <select id={idSit} value={situacao} onChange={(e) => setSituacao(e.target.value)}>
              <option value="">Todas</option>
              <option value="vencido">Vencido</option>
              <option value="vence_logo">Próximo do vencimento</option>
              <option value="ok">Ok</option>
              <option value="sem_validade">Sem validade</option>
            </select>
          </div>
        </div>
      </FolhaDeFiltros>

      <BuscarLoteRastreio
        aberto={buscandoLote}
        lojaId={loja}
        onClose={() => setBuscandoLote(false)}
        onEscolher={(id) => {
          setBuscandoLote(false);
          setRastreio(id);
        }}
      />
      <RastreioLote loteId={rastreio} onClose={() => setRastreio(null)} />
      <EtiquetarLote lote={etiquetar} onClose={() => { setEtiquetar(null); selecao.sair(); }} />
      {etiquetarVarios && (
        <FolhaEtiquetarVarios
          lotes={etiquetarVarios}
          onClose={() => {
            setEtiquetarVarios(null);
            selecao.sair();
          }}
        />
      )}
      <FolhaDarBaixa
        lote={baixa}
        onClose={() => setBaixa(null)}
        onFeito={() => {
          setBaixa(null);
          void qc.invalidateQueries({ queryKey: ["lotes-vencer"] });
          void qc.invalidateQueries({ queryKey: ["lotes-vencer-cel"] });
          void qc.invalidateQueries({ queryKey: ["lotes-item"] });
          toast("Baixa registrada como perda.");
        }}
      />
    </div>
  );
}

function FolhaDarBaixa({ lote, onClose, onFeito }: { lote: LoteSaldo | null; onClose: () => void; onFeito: () => void }) {
  const toast = useToast();
  const motivos = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")), staleTime: 60_000, enabled: !!lote });
  const [motivo, setMotivo] = useState("");
  const [quantidade, setQuantidade] = useState("");
  const idQtd = useId();
  const idMot = useId();

  useEffect(() => {
    if (lote) setQuantidade(virgula(String(parseNum(lote.saldo))));
  }, [lote]);
  useEffect(() => {
    const lista = motivos.data ?? [];
    if (lote && !motivo && lista.length) setMotivo((lista.find((m) => /vencimento/i.test(m.nome)) ?? lista[0])!.id);
  }, [lote, motivos.data, motivo]);

  const n = parseNum(quantidade) || 0;
  const max = parseNum(lote?.saldo ?? "0");

  const { executar: confirmar, ocupado: salvando } = useAcaoUnica(async () => {
    if (!lote) return;
    try {
      await api.call(
        api.client.POST("/ajustes-estoque/perdas", {
          body: { motivo_id: motivo, observacoes: `Lote ${lote.codigo}`, itens: [{ item_id: lote.item_id, quantidade: String(n), lote_id: lote.id }] },
        }),
      );
      onFeito();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível dar baixa agora."), "erro");
    }
  });

  return (
    <Folha
      aberta={!!lote}
      titulo="Registrar baixa como perda"
      onFechar={onClose}
      rodape={
        <RodapeTarefa
          secundaria={{ rotulo: "Cancelar", aoTocar: onClose }}
          acao={{
            rotulo: "Registrar baixa",
            rotuloCarregando: "Registrando…",
            carregando: salvando,
            desabilitado: !motivo || n <= 0 || n > max,
            aoTocar: confirmar,
            testid: "confirmar-baixa",
          }}
        />
      }
    >
      {lote && (
        <div className="est-filtros">
          <LinhaProduto
            como="div"
            foto={lote.foto_id}
            nome={lote.item_nome}
            secundaria={`Lote ${lote.codigo}`}
            colunas={[{ titulo: "Saldo", valor: comUnidade(qtd(lote.saldo), lote.unidade) }]}
          />
          <div className="est-campo">
            <label htmlFor={idQtd}>Quantidade da baixa</label>
            <input id={idQtd} inputMode="decimal" value={quantidade} onChange={(e) => setQuantidade(e.target.value)} />
          </div>
          <div className="est-campo">
            <label htmlFor={idMot}>Motivo da perda</label>
            <select id={idMot} value={motivo} onChange={(e) => setMotivo(e.target.value)}>
              {(motivos.data ?? []).map((m) => (
                <option key={m.id} value={m.id}>
                  {m.nome}
                </option>
              ))}
            </select>
            <ErroOpcoes q={motivos} oque="os motivos de perda" />
          </div>
        </div>
      )}
    </Folha>
  );
}

/** Impressão de etiquetas em lote para múltiplos lotes selecionados (reaproveita os modelos e `<Impressao>` de EtiquetarLote). */
function FolhaEtiquetarVarios({ lotes, onClose }: { lotes: LoteSaldo[]; onClose: () => void }) {
  const tabelas = useTabelas();
  const podeImp = usePodeImprimir()("itens.produtos");
  const modelos = useQuery({ queryKey: ["modelos-etiqueta"], queryFn: () => api.call(api.client.GET("/modelos-etiqueta")) });
  const [modeloId, setModeloId] = useState("");
  const [tabela, setTabela] = useState("");
  const [copias, setCopias] = useState("1");
  const [imprimindo, setImprimindo] = useState<{ cfg: NonNullable<typeof modelos.data>[number]["config"]; itens: Dados[] } | null>(null);
  const idMod = useId();
  const idTab = useId();
  const idCop = useId();

  const idsUnicos = Array.from(new Set(lotes.map((l) => l.item_id))).join(",");
  const itensEtq = useQuery({
    queryKey: ["etiqueta-lotes-varios", idsUnicos, tabela],
    queryFn: () => api.call(api.client.GET("/etiquetas/itens", { params: { query: { ids: idsUnicos, tabela_id: tabela || undefined, per_page: 100 } } })),
    enabled: !!idsUnicos,
  });

  const modelo = modelos.data?.find((m) => m.id === modeloId) ?? modelos.data?.[0];
  const nCopias = Math.max(0, Math.floor(parseNum(copias) || 0));
  const totalEtiquetas = nCopias * lotes.length;

  const imprimir = () => {
    if (!modelo || !itensEtq.data?.items.length || totalEtiquetas < 1 || totalEtiquetas > MAX_ETIQUETAS) return;
    const porId = new Map(itensEtq.data.items.map((x) => [x.id, x]));
    const dados: Dados[] = [];
    for (const l of lotes) {
      const it = porId.get(l.item_id);
      if (!it) continue;
      const menor = parseNum(it.valor) < parseNum(it.valor_padrao);
      const d: Dados = {
        nome: it.nome,
        codigo: it.codigo,
        codigo_barras: it.codigo_barras,
        valor: it.valor,
        lote: l.codigo,
        validade: l.validade,
        valor_de: menor ? it.valor_padrao : undefined,
        promocional: menor,
        localizacao: it.localizacao,
      };
      for (let i = 0; i < nCopias; i++) dados.push(d);
    }
    if (dados.length) setImprimindo({ cfg: modelo.config, itens: dados });
  };

  return (
    <>
      <Folha
        aberta
        titulo={`Etiquetar ${lotes.length} lotes`}
        onFechar={onClose}
        rodape={
          <RodapeTarefa
            secundaria={{ rotulo: "Cancelar", aoTocar: onClose }}
            acao={{
              rotulo: totalEtiquetas > 0 ? `Imprimir ${totalEtiquetas} etiquetas` : "Imprimir etiquetas",
              icone: Printer,
              desabilitado: !podeImp || !modelo || !itensEtq.data?.items.length || totalEtiquetas < 1 || totalEtiquetas > MAX_ETIQUETAS,
              aoTocar: imprimir,
              testid: "imprimir-etiqueta-lotes",
            }}
          />
        }
      >
        <div className="est-filtros">
          <ErroApoio consultas={[[modelos, "os modelos de etiqueta"], [tabelas, "as tabelas de preço"], [itensEtq, "o preço dos itens"]]} />
          <div className="est-campo">
            <label htmlFor={idMod}>Modelo de etiqueta</label>
            <select id={idMod} value={modelo?.id ?? ""} onChange={(e) => setModeloId(e.target.value)}>
              {(modelos.data ?? []).map((m) => (
                <option key={m.id} value={m.id}>
                  {m.nome}
                </option>
              ))}
            </select>
          </div>
          <div className="est-campo">
            <label htmlFor={idTab}>Tabela de preço</label>
            <select id={idTab} value={tabela} onChange={(e) => setTabela(e.target.value)}>
              <option value="">Tabela padrão</option>
              {(tabelas.data ?? [])
                .filter((t) => !t.padrao)
                .map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.nome}
                  </option>
                ))}
            </select>
          </div>
          <div className="est-campo">
            <label htmlFor={idCop}>Etiquetas por lote</label>
            <input id={idCop} inputMode="numeric" value={copias} onChange={(e) => setCopias(digits(e.target.value))} />
            <span className="est-campo-ajuda">
              Total: {totalEtiquetas} de até {MAX_ETIQUETAS} etiquetas.
            </span>
          </div>
        </div>
      </Folha>
      {imprimindo && <Impressao cfg={imprimindo.cfg} itens={imprimindo.itens} onFim={() => { setImprimindo(null); onClose(); }} />}
    </>
  );
}
