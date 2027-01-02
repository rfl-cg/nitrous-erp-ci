// As janelas que as ações de um documento (e da lista) abrem, iguais no computador e no celular (CEL-06).
import { lazy, Suspense } from "react";
import { CodigoGerenteModal } from "../../ui/CodigoGerenteModal";
import { QR } from "../../ui/QR";
import { Modal } from "../../ui/ui";
import type { Schemas } from "@nitrous/api-client";
import type { AcoesDoPedido, LoteAssinaturas } from "./acoesDaVenda";
import type { Etapa } from "./comum";
import { EnviarWhatsApp } from "./EnviarWhatsApp";
import { LinkPagamentoVenda } from "./LinkPagamentoVenda";

export function JanelasDoPedido({ etapa, id, d, a }: { etapa: Etapa; id: string; d: Schemas["Pedido"]; a: AcoesDoPedido }) {
  const j = a.janelas;
  return (
    <>
      <Modal open={j.linkPag} onClose={j.fecharLinkPag} title="Link de pagamento">
        {j.linkPag && <LinkPagamentoVenda pedidoId={id} />}
      </Modal>
      <Modal open={j.qr} onClose={j.fecharQr} title={etapa === "venda" ? "QR code do link de cobrança" : "QR code da proposta"}>
        <div className="qr">
          <QR texto={d.link} />
          <small className="muted">O cliente aponta a câmera para abrir {etapa === "venda" ? "a venda" : "a proposta"}.</small>
        </div>
      </Modal>
      <Modal
        open={!!j.versaoMotivo}
        onClose={j.fecharMotivo}
        title="Motivo da perda"
        footer={
          <>
            <button className="btn ghost" onClick={j.fecharMotivo}>
              Agora não
            </button>
            <button className="btn primary" onClick={j.gravarMotivo} disabled={!j.motivoEscolhido} data-testid="gravar-motivo">
              Registrar motivo
            </button>
          </>
        }
      >
        <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>Informe o motivo de este orçamento não ter sido convertido em venda. A resposta alimenta o relatório de orçamentos.</p>
        <select value={j.motivoEscolhido} onChange={(e) => j.setMotivoEscolhido(e.target.value)} aria-label="Motivo da perda" style={{ width: "100%" }}>
          <option value="">Selecione o motivo</option>
          {(a.motivos.data ?? []).map((m) => (
            <option key={m.id} value={m.id}>
              {m.nome}
            </option>
          ))}
        </select>
      </Modal>
      <CodigoGerenteModal
        aberto={j.pedeLiberar !== null}
        titulo={j.pedeLiberar?.titulo ?? ""}
        texto={j.pedeLiberar?.texto ?? null}
        acao="Liberar com o gerente"
        erro={j.erroCodigo}
        aoFechar={j.fecharLiberar}
        aoConfirmar={(c) => a.gerarVenda(c)}
      />
      {a.node}
      <EnviarWhatsApp key={String(j.zap)} aberto={j.zap} onFechar={j.fecharZap} etapa={etapa} id={id} clienteNome={d.cliente_nome} numero={a.numero ? String(a.numero) : undefined} />
    </>
  );
}

const LoteNotasModal = lazy(() => import("./LoteNotas").then((m) => ({ default: m.LoteNotasModal })));

/** O resultado das e-Assinaturas e o lote de notas, abertos pelas ações dos marcados. */
export function JanelasDoLote({
  assinaturas,
  fecharAssinaturas,
  lote,
  fecharLote,
  aoCriarLote,
}: {
  assinaturas: LoteAssinaturas | null;
  fecharAssinaturas: () => void;
  lote: { modelo: 55 | 65; ids: string[]; id: string | null } | null;
  fecharLote: () => void;
  aoCriarLote: (id: string | null) => void;
}) {
  return (
    <>
      <Modal
        open={!!assinaturas}
        onClose={fecharAssinaturas}
        title="e-Assinaturas"
        footer={
          <button className="btn primary" onClick={fecharAssinaturas}>
            Fechar
          </button>
        }
      >
        {assinaturas && (
          <div data-testid="resultado-assinaturas">
            <p>
              <b>{assinaturas.enviados}</b> link(s) de assinatura enviado(s).
            </p>
            {assinaturas.falhas.length > 0 && (
              <>
                <p className="muted">Não foi possível enviar:</p>
                <ul>
                  {assinaturas.falhas.map((m) => (
                    <li key={m}>{m}</li>
                  ))}
                </ul>
              </>
            )}
            {assinaturas.ignorados.length > 0 && (
              <>
                <p className="muted">Não receberam o link:</p>
                <ul>
                  {assinaturas.ignorados.map((i) => (
                    <li key={i.id}>
                      {i.numero ? `nº ${i.numero}` : "Documento"}
                      {i.cliente ? ` · ${i.cliente}` : ""}: {i.motivo}
                    </li>
                  ))}
                </ul>
              </>
            )}
          </div>
        )}
      </Modal>
      {lote && (
        <Suspense fallback={null}>
          <LoteNotasModal modelo={lote.modelo} ids={lote.ids} loteId={lote.id} onClose={fecharLote} onLote={aoCriarLote} />
        </Suspense>
      )}
    </>
  );
}
