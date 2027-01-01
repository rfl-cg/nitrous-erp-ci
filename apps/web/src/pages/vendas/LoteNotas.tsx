import { msgErroSimples } from "../../lib/erro";
import { type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { plural } from "../../lib/format";
import { api } from "../../lib/session";
import { Modal, useToast } from "../../ui/ui";
import { SituacaoSelo } from "../estoque/comum";
import "./lote-notas.css";
import { guardarLote } from "./loteGuardado";

// Emissão em lote das vendas selecionadas (YT-07). A fila roda no servidor, uma venda por vez; esta janela só acompanha
// (pode ser fechada e reaberta: o id do lote fica guardado neste navegador).

type Lote = Schemas["LoteNotas"];
type Item = Schemas["LoteNotasItem"];

const ROTULO: Record<Item["status"], { nome: string; cor: string }> = {
  pendente: { nome: "Na fila", cor: "cinza" },
  processando: { nome: "Enviando", cor: "amarelo" },
  autorizada: { nome: "Autorizada", cor: "verde" },
  gerada: { nome: "Rascunho", cor: "azul" },
  rejeitada: { nome: "Rejeitada", cor: "vermelho" },
  pulada: { nome: "Não emitida", cor: "cinza" },
  cancelada: { nome: "Cancelada", cor: "cinza" },
};

const andando = (l?: Lote) => !!l && (l.status === "pendente" || l.status === "executando");

export function LoteNotasModal({ modelo, ids, loteId, onClose, onLote }: { modelo: 55 | 65; ids: string[]; loteId: string | null; onClose: () => void; onLote: (id: string | null) => void }) {
  const toast = useToast();
  const qc = useQueryClient();
    const [emitir, setEmitir] = useState(true);
  const [enviando, setEnviando] = useState(false);
  const lote = useQuery({
    queryKey: ["lote-notas", loteId],
    enabled: !!loteId,
    queryFn: () => api.call(api.client.GET("/fiscal/notas-lote/{id}", { params: { path: { id: loteId! } } })),
    refetchInterval: (q) => (andando(q.state.data) ? 1200 : false),
    retry: false,
  });
  const l = lote.data;
  const m = l?.modelo ?? modelo; // um lote reaberto traz o próprio modelo
  const nome = m === 55 ? "NF-e" : "NFC-e";
  const atualizar = () => {
    qc.invalidateQueries({ queryKey: ["lote-notas", loteId] });
    qc.invalidateQueries({ queryKey: ["/vendas"] }); // chave-dinamica: [E.api, query] em vendas/Lista.tsx (E.api = /vendas ou /orcamentos)
  };
  const erro = (e: unknown, padrao: string) => toast(msgErroSimples(e, padrao), "erro");
  const iniciar = async () => {
    setEnviando(true);
    try {
      const r = await api.call(api.client.POST("/fiscal/notas-lote", { body: { modelo, pedido_ids: ids, emitir } }));
      guardarLote(r.id);
      onLote(r.id);
    } catch (e) {
      erro(e, `Não foi possível iniciar a ${nome} em lote.`);
    } finally {
      setEnviando(false);
    }
  };
  const cancelar = async () => {
    try {
      await api.call(api.client.POST("/fiscal/notas-lote/{id}/cancelar", { params: { path: { id: loteId! } } }));
      atualizar();
    } catch (e) {
      erro(e, "Não foi possível cancelar o lote.");
    }
  };
  const repetir = async () => {
    try {
      await api.call(api.client.POST("/fiscal/notas-lote/{id}/repetir", { params: { path: { id: loteId! } } }));
      atualizar();
    } catch (e) {
      erro(e, "Não foi possível tentar novamente.");
    }
  };
  const fechar = () => {
    if (lote.isError || l?.status === "concluido" || l?.status === "cancelado") {
      guardarLote(null);
      onLote(null);
    }
    onClose();
  };

  const c = l?.contagem;
  const feitas = c ? c.total - c.pendentes : 0;
  const rotuloModelo = (it: Item) => (it.nota_id ? `${nome} nº ${it.nota_numero}` : "");
  const linkNota = (it: Item) => {
    if (!it.nota_id) return null;
    const base = m === 55 ? "/fiscal/nfe" : "/fiscal/nfce";
    const edita = it.status === "rejeitada" || it.status === "gerada";
    return (
      <Link to={(edita ? `${base}/$id/editar` : `${base}/$id`) as "/fiscal/nfe/$id"} params={{ id: it.nota_id }} onClick={onClose} data-testid="lote-nota-link">
        {rotuloModelo(it)}
      </Link>
    );
  };

  const rodape = !loteId ? (
    <>
      <button className="btn ghost" onClick={onClose}>
        Cancelar
      </button>
      <button className="btn primary" onClick={iniciar} disabled={enviando} data-testid="lote-iniciar">
        {emitir ? `Gerar e emitir ${ids.length} ${nome}` : `Gerar ${ids.length} ${plural(ids.length, "rascunho", "rascunhos")}`}
      </button>
    </>
  ) : (
    <>
      {andando(l) && l?.pode_cancelar && (
        <button className="btn ghost" onClick={cancelar} disabled={l?.cancelando} data-testid="lote-cancelar">
          {l?.cancelando ? "Cancelando as pendentes…" : "Cancelar pendentes"}
        </button>
      )}
      {l && !andando(l) && ((c?.rejeitadas ?? 0) > 0 || l.status === "pausado" || l.status === "interrompido") && (
        <button className="btn" onClick={repetir} data-testid="lote-repetir">
          {c!.rejeitadas > 0 ? `Tentar novamente as rejeitadas (${c!.rejeitadas})` : "Retomar processamento"}
        </button>
      )}
      <button className="btn primary" onClick={fechar} data-testid="lote-fechar">
        {andando(l) ? "Fechar e manter em execução" : "Fechar"}
      </button>
    </>
  );

  return (
    <Modal open onClose={loteId ? fechar : onClose} title={loteId ? `${nome} em lote` : `Gerar ${nome} de ${ids.length} vendas`} wide footer={rodape}>
      {!loteId ? (
        <div className="lote-notas">
          <label className="lote-opcao">
            <input type="checkbox" checked={emitir} onChange={(e) => setEmitir(e.target.checked)} data-testid="lote-emitir" />
            <span>
              Enviar à SEFAZ depois de gerar
              <small>Uma venda por vez, na ordem da numeração. Uma falha não interrompe as demais, e vendas com nota são ignoradas. Desmarcado, apenas os rascunhos são criados.</small>
            </span>
          </label>
        </div>
      ) : lote.isError ? (
        <p className="alert" role="alert">
          Não encontramos este lote. Ele pode ser de outra empresa ou já ter sido removido.
        </p>
      ) : !l ? (
        <p className="muted" role="status">Carregando…</p>
      ) : (
        <div className="lote-notas" data-testid="lote-notas" data-status={l.status}>
          <div className="lote-resumo" aria-live="polite">
            <span>
              <b>{feitas}</b> de <b>{c!.total}</b> vendas processadas
              {l.status === "cancelado" && " · cancelado"}
              {l.status === "interrompido" && " · interrompido (o servidor reiniciou): use «Tentar novamente»"}
              {l.status === "pausado" && " · pausado"}
            </span>
            <span>{andando(l) ? "O processamento continua no servidor: esta janela pode ser fechada." : "Concluído."}</span>
          </div>
          {l.status === "pausado" && l.pausa_motivo && (
            <p className="alert" role="alert" data-testid="lote-pausa">
              {l.pausa_motivo}
            </p>
          )}
          <div className="lote-barra" role="progressbar" aria-valuemin={0} aria-valuemax={c!.total} aria-valuenow={feitas} aria-label="Andamento do lote">
            <i style={{ ["--p" as string]: c!.total ? feitas / c!.total : 0 }} />
          </div>
          <div className="lote-contagem">
            {c!.autorizadas > 0 && <span className="ok">{c!.autorizadas} {plural(c!.autorizadas, "autorizada", "autorizadas")}</span>}
            {c!.geradas > 0 && <span className="ok">{c!.geradas} {plural(c!.geradas, "rascunho", "rascunhos")}</span>}
            {c!.rejeitadas > 0 && <span className="ruim">{c!.rejeitadas} {plural(c!.rejeitadas, "rejeitada", "rejeitadas")}</span>}
            {c!.puladas > 0 && <span>{c!.puladas} {plural(c!.puladas, "pulada", "puladas")}</span>}
            {c!.canceladas > 0 && <span>{c!.canceladas} {plural(c!.canceladas, "cancelada", "canceladas")}</span>}
          </div>
          <ul className="lote-lista">
            {l.itens.map((it) => (
              <li key={it.id} data-testid="lote-item" data-status={it.status}>
                <div className="quem">
                  <b>Venda {it.numero_venda ?? "—"}</b> · {it.cliente_nome || "Consumidor"}
                  {it.motivo && <small className={it.status === "rejeitada" ? "erro" : ""}>{it.motivo}</small>}
                </div>
                <div className="acao">
                  {linkNota(it)}
                  <SituacaoSelo s={ROTULO[it.status]} />
                </div>
              </li>
            ))}
          </ul>
        </div>
      )}
    </Modal>
  );
}
