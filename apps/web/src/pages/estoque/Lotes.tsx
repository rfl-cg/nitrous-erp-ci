import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroSimples } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { CheckCircle, DownloadSimple, MagnifyingGlass, Printer, TreeStructure, Trash } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useState } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { brl } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { useExportarCsv } from "../../ui/useExportarCsv";
import { Empty, Field, Input, Modal, Select, Spinner, useToast, ThAcoes } from "../../ui/ui";
import { ChipFiltro } from "../../ui/ChipFiltro";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroOpcoes } from "../../ui/ErroCarregar";
import { useGrupos, nomeGrupo } from "../itens/comum";
import { dataBRd, EstoqueTabs } from "./comum";
import { BuscarLoteRastreio, RastreioLote } from "./LoteRastreio";
import { EtiquetarLote } from "./EtiquetarLote";
import { prazoLote, SeloLote, type LoteSaldo } from "./loteComum";
import { useLojas } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { parseNum, qtd, virgula } from "../../lib/numeros";
import { ComMicrofone } from "../../ui/Microfone";

const PRAZOS = [
  { value: "30", label: "até 30 dias" },
  { value: "60", label: "até 60 dias" },
  { value: "90", label: "até 90 dias" },
  { value: "-1", label: "Todos os lotes" },
];

const LotesCelular = lazy(() => import("./celular/LotesCelular"));

/** Estoque › Lotes: o que vence, por loja. «Dar baixa» registra a perda por vencimento (OE-09) do lote escolhido. */
export function LotesVencer() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <LotesCelular />
    </Suspense>
  ) : (
    <LotesVencerDeMesa />
  );
}

function LotesVencerDeMesa() {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const me = useMe();
  const lojas = useLojas();
  const grupos = useGrupos();
  const qc = useQueryClient();
  const toast = useToast();
  const [prazo, setPrazo] = useState("60");
  // o aviso do sino (LOT-01) abre a lista já filtrada: /estoque/lotes?situacao=vencido&loja_id=…
  const [lojaId, setLojaId] = useState(() => new URLSearchParams(window.location.search).get("loja_id") ?? "");
  const [grupoId, setGrupoId] = useState("");
  const [situacao, setSituacao] = useState(() => {
    const s = new URLSearchParams(window.location.search).get("situacao");
    return s === "vencido" || s === "vence_logo" ? s : "";
  });
  const [busca, setBusca] = useState("");
  const q = useDebouncedValor(busca, 250);
  const [page, setPage] = usePaginaQueReinicia(q); // volta à 1 junto com a busca atrasada, sem consulta com a página velha
  const [baixa, setBaixa] = useState<LoteSaldo | null>(null);
  const [etiquetar, setEtiquetar] = useState<LoteSaldo | null>(null);
  const aplicar = (set: (v: string) => void) => (v: string) => (set(v), setPage(1)); // filtro novo volta à página 1, ao escolher e ao limpar
  const [rastreio, setRastreio] = useState<string | null>(null); // LOT-02
  const [buscandoLote, setBuscandoLote] = useState(false);
  const loja = lojaId || me.data?.loja_atual?.id || "";
  const query = { loja_id: loja || undefined, grupo_id: grupoId || undefined, q: q || undefined, situacao: (situacao || undefined) as "vencido" | undefined, prazo_dias: Number(prazo) };
  const lista = useQuery({
    queryKey: ["lotes-vencer", query, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/lotes-estoque", { params: { query: { ...query, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: !!loja,
  });
  const r = lista.data?.resumo;
  const total = lista.data?.total ?? 0;
  const custos = r?.valor_em_risco !== "" && r?.valor_em_risco !== undefined;
  const filtrando = !!(situacao || grupoId || q) || prazo !== "-1";
  const { exportar, exportando } = useExportarCsv(async () => {
    const todos = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/lotes-estoque", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["Lote", "Produto", "Código", "Validade", "Situação", "Saldo", ...(custos ? ["Valor"] : [])]].concat(
      todos.map((l) => [l.codigo, l.item_nome, l.item_codigo, l.validade, l.situacao, l.saldo, ...(custos ? [l.valor] : [])]),
    );
    salvarCsv(linhas, "lotes-a-vencer.csv", { quebra: "\n" });
  }, "Não foi possível exportar os lotes.");

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>A vencer</h1>
          <div className="sub">Lotes com saldo, ordenados pelo vencimento. O aviso de cada produto define o «Próximo do vencimento».</div>
        </div>
        <div className="actions">
          <button className="btn" onClick={() => setBuscandoLote(true)} data-testid="rastrear-lote">
            <TreeStructure className="ic" />
            Rastrear lote
          </button>
          <button className="btn ghost" onClick={() => void exportar()} disabled={total === 0 || exportando}>
            <DownloadSimple className="ic" />
            {exportando ? "Exportando…" : "Exportar"}
          </button>
        </div>
      </div>
      <EstoqueTabs />
      <ErroApoio consultas={[[lojas, OQUE.lojas], [grupos, OQUE.grupos]]} />

      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os lotes"
        vazio={r && r.controlam_lote === 0 ? (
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
        ) : null}
      >
        <>
          {r && (
            <div className="lote-resumo reveal" data-testid="resumo-lotes">
              <div>
                <span>Vencidos</span>
                <b className="num">{r.vencidos} {r.vencidos === 1 ? "lote" : "lotes"}</b>
                <small>{custos ? `${brl(r.vencidos_valor)} em estoque` : `${qtd(r.vencidos_qtd)} un.`}</small>
              </div>
              <div>
                <span>Vencem em 30 dias</span>
                <b className="num">{r.vencem_30} {r.vencem_30 === 1 ? "lote" : "lotes"}</b>
                <small>{qtd(r.vencem_30_qtd)} un.{custos && ` · ${brl(r.vencem_30_valor)}`}</small>
              </div>
              <div>
                <span>Vencem em 60 dias</span>
                <b className="num">{r.vencem_60} {r.vencem_60 === 1 ? "lote" : "lotes"}</b>
                <small>{qtd(r.vencem_60_qtd)} un.{custos && ` · ${brl(r.vencem_60_valor)}`}</small>
              </div>
              {custos && (
                <div className="risco">
                  <span>Valor em risco</span>
                  <b className="num">{brl(r.valor_em_risco)}</b>
                  <small>vencidos e até 60 dias</small>
                </div>
              )}
            </div>
          )}
          <div className="toolbar reveal">
            <ChipFiltro rotulo="Prazo" valor={prazo} opcoes={PRAZOS} aoEscolher={aplicar(setPrazo)} padrao="60" alturaMax={320} comTitulo ausente="…" />
            {(lojas.data ?? []).length > 1 && <ChipFiltro rotulo="Loja" valor={lojaId} opcoes={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aoEscolher={aplicar(setLojaId)} alturaMax={320} comTitulo ausente="…" />}
            <ChipFiltro rotulo="Categoria" valor={grupoId} opcoes={(grupos.data ?? []).map((g) => ({ value: g.id, label: nomeGrupo(g) }))} aoEscolher={aplicar(setGrupoId)} alturaMax={320} comTitulo ausente="…" />
            <ChipFiltro rotulo="Situação" valor={situacao} opcoes={[{ value: "vencido", label: "Vencido" }, { value: "vence_logo", label: "Próximo do vencimento" }, { value: "ok", label: "Ok" }, { value: "sem_validade", label: "Sem validade" }]} aoEscolher={aplicar(setSituacao)} alturaMax={320} comTitulo ausente="…" />
            <ComMicrofone linha aoTexto={setBusca}>
              <input className="mini" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Produto ou lote" aria-label="Buscar produto ou lote" style={{ minWidth: 180 }} />
            </ComMicrofone>
          </div>
          {total === 0 ? (
            <Empty
              icon={<CheckCircle className="ic" />}
              title={filtrando ? "Nenhum lote nesse recorte" : "Nenhum lote com saldo"}
              text={filtrando ? "Amplie o prazo ou limpe os filtros para ver mais lotes." : "As entradas com lote e validade aparecem aqui."}
            />
          ) : (
            <TabelaResponsiva rotulo="Lotes"
              className="table-wrap reveal"
              colunas={[
                { id: "0", label: "Lote", prioridade: 1 },
                { id: "1", label: "Produto", prioridade: 1 },
                { id: "2", label: "Validade", prioridade: 1 },
                { id: "3", label: "Saldo", prioridade: 1 },
                { id: "4", label: "Situação", prioridade: 1 },
                { id: "5", label: "", prioridade: 1, papel: "acoes" },
              ]}
            >
              <table data-testid="tabela-lotes">
                <thead>
                  <tr>
                    <th>Lote</th>
                    <th>Produto</th>
                    <th>Validade</th>
                    <th className="r">Saldo</th>
                    <th>Situação</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {lista.data?.items.map((l, k) => (
                    <tr key={l.id} style={{ ["--i" as string]: k }} data-testid="lote-vencer">
                      <td className="mono lote-codigo">{l.codigo}</td>
                      <td><CelulaProduto foto={l.foto_id}>{l.item_nome}</CelulaProduto></td>
                      <td>
                        {l.validade ? dataBRd(l.validade) : "—"}
                        <br />
                        <small className="muted">{prazoLote(l.dias_para_vencer)}</small>
                      </td>
                      <td className="r num">
                        {qtd(l.saldo)} {l.unidade}
                      </td>
                      <td>
                        <SeloLote situacao={l.situacao} />
                      </td>
                      <td className="r">
                        <button className="btn lote-rastrear" onClick={() => setRastreio(l.id)} aria-label={`Rastrear o lote ${l.codigo} de ${l.item_nome}`}>
                          <TreeStructure className="ic" />
                          Rastrear
                        </button>
                        {can("itens.produtos.ver") && (
                          <button className="btn lote-baixa" onClick={() => setEtiquetar(l)} aria-label={`Etiquetar o lote ${l.codigo} de ${l.item_nome}`} data-testid="etiquetar-lote">
                            <Printer className="ic" />
                            Etiquetar
                          </button>
                        )}
                        {can("estoque.ajustes.criar") && (
                          <button className="btn lote-baixa" onClick={() => setBaixa(l)} aria-label={`Dar baixa no lote ${l.codigo} de ${l.item_nome}`}>
                            <Trash className="ic" />
                            Registrar baixa
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
          <RodapePaginacao pagina={page} total={total} tamanho={registrosPorPagina} paginar={setPage} nome="lotes" esconder="tudo" />
        </>
      </CorpoDaLista>
      <BuscarLoteRastreio aberto={buscandoLote} lojaId={loja} onClose={() => setBuscandoLote(false)} onEscolher={(id) => (setBuscandoLote(false), setRastreio(id))} />
      <RastreioLote loteId={rastreio} onClose={() => setRastreio(null)} />
      <EtiquetarLote lote={etiquetar} onClose={() => setEtiquetar(null)} />
      <DarBaixa lote={baixa} onClose={() => setBaixa(null)} onFeito={() => (setBaixa(null), qc.invalidateQueries({ queryKey: ["lotes-vencer"] }), qc.invalidateQueries({ queryKey: ["lotes-item"] }), toast("Baixa registrada como perda."))} />
    </>
  );
}

/** «Dar baixa como perda»: usa o motivo «Vencimento» da lista de motivos (OE-09). */
function DarBaixa({ lote, onClose, onFeito }: { lote: LoteSaldo | null; onClose: () => void; onFeito: () => void }) {
  const toast = useToast();
  const motivos = useQuery({ queryKey: ["motivos-perda-estoque"], queryFn: () => api.call(api.client.GET("/motivos-perda-estoque")), staleTime: 60_000, enabled: !!lote });
  const [motivo, setMotivo] = useState("");
  const [quantidade, setQuantidade] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (lote) setQuantidade(virgula(String(parseNum(lote.saldo))));
  }, [lote]);
  useEffect(() => {
    const lista = motivos.data ?? [];
    if (lote && !motivo && lista.length) setMotivo((lista.find((m) => /vencimento/i.test(m.nome)) ?? lista[0]).id);
  }, [lote, motivos.data, motivo]);
  const n = parseNum(quantidade) || 0;
  const confirmar = async () => {
    if (!lote) return;
    setSalvando(true);
    try {
      await api.call(api.client.POST("/ajustes-estoque/perdas", { body: { motivo_id: motivo, observacoes: `Lote ${lote.codigo}`, itens: [{ item_id: lote.item_id, quantidade: String(n), lote_id: lote.id }] } }));
      onFeito();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível dar baixa agora."), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open={!!lote}
      onClose={onClose}
      title="Dar baixa como perda"
      footer={
        <>
          <button className="btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={confirmar} disabled={salvando || !motivo || n <= 0 || n > parseNum(lote?.saldo ?? "0")} data-testid="confirmar-baixa">
            Registrar baixa
          </button>
        </>
      }
    >
      {lote && (
        <div className="lote-escolha">
          <p className="lote-sub">
            <CelulaProduto foto={lote.foto_id}>{lote.item_nome} · lote <b className="mono">{lote.codigo}</b> · saldo {qtd(lote.saldo)} {lote.unidade}</CelulaProduto>
          </p>
          <div className="fgrid">
            <Field label="Quantidade" req>
              <Input inputMode="decimal" value={quantidade} onChange={(e) => setQuantidade(e.target.value)} aria-label="Quantidade da baixa" />
            </Field>
            <Field label="Motivo" req>
              <Select value={motivo} onChange={(e) => setMotivo(e.target.value)} options={(motivos.data ?? []).map((m) => ({ value: m.id, label: m.nome }))} aria-label="Motivo da perda" />
              <ErroOpcoes q={motivos} oque="os motivos de perda" />
            </Field>
          </div>
        </div>
      )}
    </Modal>
  );
}
