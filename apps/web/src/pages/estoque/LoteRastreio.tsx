import { FotoProduto } from "../../ui/FotoProduto";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { DownloadSimple, Megaphone, MagnifyingGlass } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { brl } from "../../lib/format";
import { fmtData, fmtHora } from "../../lib/datas";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { Empty, Modal, Spinner, useToast } from "../../ui/ui";
import { useExportacao } from "../../ui/useExportacao";
import { dataBRd } from "./comum";
import { useDebouncedValor } from "../../lib/debounce";
import { qtd } from "../../lib/numeros";
import { ComMicrofone } from "../../ui/Microfone";

type Rastro = Schemas["RastroLote"];
type Evento = Schemas["RastroEvento"];

/** LOT-02: para onde o lote foi e de onde veio (recall). Mesmo serviço da rota GET /lotes-estoque/{id}/rastreio e do MCP `rastrear_lote`. */
export function useRastreioLote(loteId: string | null) {
  return useQuery({
    queryKey: ["lote-rastreio", loteId],
    queryFn: () => api.call(api.client.GET("/lotes-estoque/{id}/rastreio", { params: { path: { id: loteId ?? "" } } })),
    enabled: !!loteId,
  });
}

function dataHora(iso: string) {
  const d = new Date(iso);
  return `${fmtData(d)} ${fmtHora(d)}`;
}

function LinhaEvento({ e, unidade, custos }: { e: Evento; unidade: string; custos: boolean }) {
  const sinal = e.movimento === "entrada" ? "+" : "−";
  return (
    <li className="rastro-linha" data-testid="rastro-evento" data-tipo={e.tipo}>
      <div className="rastro-quem">
        <b>{e.rotulo}{e.numero ? ` nº ${e.numero}` : ""}</b>
        <small>
          {e.contraparte || "—"} · {e.loja_nome} · {dataHora(e.quando)}
          {e.nfe_numero && ` · NF-e ${e.nfe_numero}`}
          {e.data_compra && ` · emitida em ${dataBRd(e.data_compra)}`}
        </small>
      </div>
      <div className="rastro-qtd num">
        {sinal} {qtd(e.quantidade)} {unidade}
        {custos && e.valor !== "" && <small>{brl(e.valor)}</small>}
      </div>
    </li>
  );
}

/** Drawer (folha no toque) com a história do lote: para trás, para a frente, saldo por loja e clientes afetados. */
export function RastreioLote({ loteId, onClose }: { loteId: string | null; onClose: () => void }) {
  const can = useCan();
  const toast = useToast();
  const { baixar, baixando, node: exportacaoNode } = useExportacao();
  const navigate = useNavigate();
  const q = useRastreioLote(loteId);
  const r: Rastro | undefined = q.data;
  const [avisando, setAvisando] = useState(false);
  const custos = !!r?.eventos.some((e) => e.valor !== "");
  const tras = r?.eventos.filter((e) => e.sentido === "tras") ?? [];
  const frente = r?.eventos.filter((e) => e.sentido === "frente") ?? [];

  const exportar = async (formato: "csv" | "pdf") => {
    if (!r) return;
    await baixar(`/lotes-estoque/${r.id}/rastreio/clientes?formato=${formato}`, { falha: "Não foi possível gerar o arquivo agora." }, { pedir: `/lotes-estoque/${r.id}/rastreio/clientes/aprovacao` });
  };
  // «Avisar clientes» só prepara o público salvo em Marketing (MK-04); nada é enviado daqui (regra 9).
  const avisar = async () => {
    if (!r) return;
    setAvisando(true);
    try {
      await api.call(api.client.POST("/marketing/publicos", { body: { nome: `Recall lote ${r.codigo} · ${r.item_nome}`.slice(0, 100), combinar: "e", condicoes: [{ tipo: "lote", id: r.id }] } }));
      toast("Público preparado em Marketing. Nada foi enviado.", "ok", { rotulo: "Abrir", aoTocar: () => void navigate({ to: "/marketing/promocoes" }) });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível preparar o público agora."), "erro");
    } finally {
      setAvisando(false);
    }
  };

  return (
    <Modal open={!!loteId} onClose={onClose} title="Rastreio do lote" wide>
      {exportacaoNode}
      {q.isLoading || !loteId ? (
        <Spinner />
      ) : q.isError || !r ? (
        <Empty title="Não foi possível abrir o rastreio" text={msgErroLeitura(q.error, "Tente novamente em instantes.")} />
      ) : (
        <div className="rastro" data-testid="rastreio-lote">
          <p className="lote-sub">
            <CelulaProduto foto={r.foto_id}>
              {r.item_nome} · lote <b className="mono">{r.codigo}</b>
              {r.validade && ` · validade ${dataBRd(r.validade)}`}
            </CelulaProduto>
          </p>
          <div className="lote-resumo rastro-resumo">
            <div><span>Recebido</span><b className="num">{qtd(r.resumo.recebido)} {r.unidade}</b></div>
            <div><span>Vendido</span><b className="num">{qtd(r.resumo.vendido)} {r.unidade}</b><small>{qtd(r.resumo.devolvido)} devolvidos</small></div>
            <div><span>Perdido</span><b className="num">{qtd(r.resumo.perdido)} {r.unidade}</b></div>
            <div><span>Saldo atual</span><b className="num">{qtd(r.resumo.saldo_atual)} {r.unidade}</b>
              <small>{r.saldos.length ? r.saldos.map((s) => `${s.loja_nome}: ${qtd(s.saldo)}`).join(" · ") : "sem saldo"}</small></div>
          </div>

          <h3 className="rastro-h">Origem</h3>
          {tras.length ? <ul className="rastro-lista" data-testid="rastro-tras">{tras.map((e, i) => <LinhaEvento key={i} e={e} unidade={r.unidade} custos={custos} />)}</ul> : <p className="lote-vazio">Nenhuma entrada registrada para este lote.</p>}

          <h3 className="rastro-h">Destino</h3>
          {frente.length ? <ul className="rastro-lista" data-testid="rastro-frente">{frente.map((e, i) => <LinhaEvento key={i} e={e} unidade={r.unidade} custos={custos} />)}</ul> : <p className="lote-vazio">Nenhuma saída registrada para este lote.</p>}

          <div className="rastro-cab">
            <h3 className="rastro-h" data-testid="rastro-clientes-titulo">Clientes com o lote ({r.clientes.length})</h3>
            <div className="rastro-acoes">
              <button className="btn" onClick={() => void exportar("csv")} disabled={baixando || !r.clientes.length}>
                <DownloadSimple className="ic down" />CSV
              </button>
              <button className="btn" onClick={() => void exportar("pdf")} disabled={baixando || !r.clientes.length}>
                <DownloadSimple className="ic down" />PDF
              </button>
              {can("marketing.promocoes.editar") && (
                <button className="btn primary" onClick={() => void avisar()} disabled={avisando || !r.clientes.length} data-testid="avisar-clientes">
                  <Megaphone className="ic" />Avisar clientes
                </button>
              )}
            </div>
          </div>
          {r.clientes.length ? (
            <ul className="rastro-lista" data-testid="rastro-clientes">
              {r.clientes.map((c) => (
                <li key={c.pedido_id} className="rastro-linha">
                  <div className="rastro-quem">
                    <b>{c.nome}</b>
                    <small>
                      Venda nº {c.venda} · {dataBRd(c.data)} · {c.loja_nome}
                      {(c.telefone || c.email) && ` · ${[c.telefone, c.email].filter(Boolean).join(" · ")}`}
                    </small>
                  </div>
                  <div className="rastro-qtd num">{qtd(c.com_cliente)} {r.unidade}{c.devolveu !== "0" && <small>comprou {qtd(c.comprou)}</small>}</div>
                </li>
              ))}
            </ul>
          ) : (
            <p className="lote-vazio">Nenhuma unidade vendida deste lote permanece com clientes.</p>
          )}
          <p className="lote-nota">«Avisar clientes» só prepara o público em Marketing; o envio é decidido lá.</p>
        </div>
      )}
    </Modal>
  );
}

/** Acha um lote (inclusive o que já saiu todo) pelo produto ou pelo código, para abrir o rastreio. */
export function BuscarLoteRastreio({ aberto, lojaId, onClose, onEscolher }: { aberto: boolean; lojaId: string; onClose: () => void; onEscolher: (id: string) => void }) {
  const [busca, setBusca] = useState("");
  const q = useDebouncedValor(busca.trim(), 250);
  const lista = useQuery({
    queryKey: ["lotes-rastrear-busca", lojaId, q],
    queryFn: () => api.call(api.client.GET("/lotes-estoque", { params: { query: { loja_id: lojaId || undefined, q, todos: true, per_page: 20 } } })),
    enabled: aberto && q.length >= 2 && !!lojaId,
    placeholderData: keepPreviousData,
  });
  return (
    <Modal open={aberto} onClose={onClose} title="Rastrear um lote">
      <div className="rastro-busca">
        <label className="rastro-campo">
          <MagnifyingGlass className="ic" />
          <ComMicrofone aoTexto={setBusca}>
            <input className="mini" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Produto ou código do lote" aria-label="Buscar lote para rastrear" autoFocus />
          </ComMicrofone>
        </label>
        {q.length < 2 ? (
          <p className="lote-vazio">Digite o código do lote ou o nome do produto (a loja atual).</p>
        ) : (
          <CorpoDaLista
            q={lista}
            oque="os lotes"
            vazio={!lista.data?.items.length ? <p className="lote-vazio">Nenhum lote encontrado nesta loja.</p> : null}
          >
            <ul className="rastro-lista" data-testid="rastro-busca-lista">
            {(lista.data?.items ?? []).map((l) => (
              <li key={l.id}>
                <button className="rastro-linha rastro-pick" onClick={() => onEscolher(l.id)}>
                  <FotoProduto id={l.foto_id} w={96} className="cp-foto-mini" />
                  <div className="rastro-quem">
                    <b className="mono">{l.codigo}</b>
                    <small>{l.item_nome}{l.validade && ` · validade ${dataBRd(l.validade)}`}</small>
                  </div>
                  <div className="rastro-qtd num">{qtd(l.saldo)} {l.unidade}</div>
                </button>
              </li>
            ))}
          </ul>
          </CorpoDaLista>
        )}
      </div>
    </Modal>
  );
}
