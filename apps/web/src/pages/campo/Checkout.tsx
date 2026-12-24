import { Timer } from "@phosphor-icons/react";
import { useState } from "react";
import { useAgora } from "../../lib/agora";
import { fmtDiaSemanaMes, fmtHora, hojeISO, somaDias } from "../../lib/datas";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { Sheet, useToast } from "../../ui/ui";
import type { Escopo } from "../../lib/offline/armazem";
import { enfileirarCheckout, juntarMotivos, MOTIVOS_SEM_PEDIDO } from "./rota-local";
import { DitarVisita } from "./DitarVisita";
import { descartarDitado, type RascunhoDitado } from "./visita-ditada";
import { aplicarRascunho } from "./visita-ditada-regras";
import "./crm-campo.css";

export type AlvoCheckout = { visita_id: string; cliente_id: string; nome: string; checkin_em?: string | null; frequencia?: string };

const INTERVALO: Record<string, number> = { semanal: 7, quinzenal: 14, mensal: 30 };
const maisDias = (n: number) => somaDias(hojeISO(), n);
const dataBR = (iso: string) => fmtDiaSemanaMes(`${iso}T12:00:00`, "short");

/** Tempo desde o check-in, «mm:ss» ou «h:mm:ss». */
function useCronometro(desde: Date | null) {
  const agora = useAgora(1000, !!desde);
  if (!desde) return { texto: "--:--", min: 0 };
  const s = Math.max(0, Math.floor((agora - desde.getTime()) / 1000));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = s % 60;
  const dois = (n: number) => String(n).padStart(2, "0");
  return { texto: h > 0 ? `${h}:${dois(m)}:${dois(ss)}` : `${dois(m)}:${dois(ss)}`, min: Math.round(s / 60) };
}

/** Visita em andamento: o resultado (vendeu ou não e por quê), a nota e a próxima visita. O check-out guarda a duração. */
export function CheckoutSheet({ alvo, escopo, onFechar, onPedido }: { alvo: AlvoCheckout | null; escopo: Escopo | undefined; onFechar: () => void; onPedido?: (a: AlvoCheckout) => void }) {
  const toast = useToast();
  const [resultado, setResultado] = useState<"pedido" | "sem_pedido" | null>(null);
  const [motivos, setMotivos] = useState<string[]>([]);
  const [nota, setNota] = useState("");
  const [proxima, setProxima] = useState("");
  const [enviando, setEnviando] = useState(false);
  const desde = alvo?.checkin_em ? new Date(alvo.checkin_em) : null;
  const cron = useCronometro(desde && !isNaN(desde.getTime()) ? desde : null);

  useReiniciarAoTrocar(alvo?.visita_id, () => {
    if (!alvo) return;
    setResultado(null);
    setMotivos([]);
    setNota("");
    setProxima("");
  });

  if (!alvo) return <Sheet open={false} onClose={onFechar} title="Visita em andamento">{null}</Sheet>;
  const dias = alvo.frequencia ? INTERVALO[alvo.frequencia] : undefined;
  const sugerida = dias ? maisDias(dias) : "";
  const pronto = resultado === "pedido" || (resultado === "sem_pedido" && motivos.length > 0);

  // CRM-G08: a fala só PREENCHE os campos abaixo; gravar continua sendo o «Fazer check-out» (e o service do check-out não mudou)
  const aplicarFala = (r: RascunhoDitado) => {
    const c = aplicarRascunho({ resultado, motivos, nota, proxima }, r, MOTIVOS_SEM_PEDIDO);
    setResultado(c.resultado);
    setMotivos(c.motivos);
    setNota(c.nota);
    setProxima(c.proxima);
  };

  const concluir = async () => {
    if (!escopo || !resultado || enviando) return;
    setEnviando(true);
    try {
      await enfileirarCheckout(escopo, { visita_id: alvo.visita_id, cliente_nome: alvo.nome, resultado, motivo_sem_pedido: juntarMotivos(motivos), nota, proxima_visita: proxima || sugerida || undefined });
      // melhor-esforço: a fala guardada desta visita não serve mais; se não saiu agora, o rascunho só fica sem uso até a próxima limpeza do aparelho
      void descartarDitado(escopo, alvo.visita_id).catch(() => undefined);
      toast(cron.min > 0 ? `Visita concluída · ${cron.min} min` : "Visita concluída");
      onFechar();
    } catch {
      toast("Não foi possível guardar o check-out neste aparelho.", "erro");
    } finally {
      setEnviando(false);
    }
  };

  return (
    <Sheet
      open
      onClose={onFechar}
      title={`Visita em andamento · ${alvo.nome}`}
      footer={<><button type="button" className="btn" onClick={onFechar} disabled={enviando}>Voltar</button><button type="button" className="btn primary" onClick={() => void concluir()} disabled={!pronto || enviando} data-testid="crm-checkout-concluir">Fazer check-out{cron.min > 0 ? ` · ${cron.min} min` : ""}</button></>}
    >
      <div className="crm-co" data-testid="crm-checkout">
        <div className="crm-timer"><Timer className="ic" /><div><span className="num" data-testid="crm-cronometro">{cron.texto}</span><small>{desde ? `Check-in ${fmtHora(desde)}` : "Visita em andamento"}</small></div></div>
        <DitarVisita key={alvo.visita_id} escopo={escopo} visitaId={alvo.visita_id} clienteNome={alvo.nome} onAplicar={aplicarFala} />
        <div className="cp-lab"><span>Como foi a visita?</span></div>
        <div className="crm-escolha" role="group" aria-label="Resultado">
          <button type="button" aria-pressed={resultado === "pedido"} onClick={() => setResultado("pedido")} data-testid="crm-vendeu">Vendeu</button>
          <button type="button" aria-pressed={resultado === "sem_pedido"} onClick={() => setResultado("sem_pedido")} data-testid="crm-nao-vendeu">Não vendeu</button>
        </div>
        {resultado === "pedido" && onPedido && (
          <button type="button" className="btn crm-pedido" onClick={() => onPedido(alvo)} data-testid="crm-fazer-pedido">Fazer ou abrir o pedido deste cliente</button>
        )}
        {resultado === "sem_pedido" && (
          <>
            <div className="cp-lab"><span>Motivo (um ou mais)</span><span className="crm-obrig">obrigatório</span></div>
            <div className="rt-motivos" role="group" aria-label="Motivo">
              {MOTIVOS_SEM_PEDIDO.map((m) => (
                <button type="button" key={m} aria-pressed={motivos.includes(m)} onClick={() => setMotivos((l) => (l.includes(m) ? l.filter((x) => x !== m) : [...l, m]))}>{m}</button>
              ))}
            </div>
          </>
        )}
        <div className="rt-campo">
          <label htmlFor="crm-nota">Observação <span className="rt-opc">(aparece no Cliente 360 da próxima visita)</span></label>
          <textarea id="crm-nota" className="in" rows={3} maxLength={500} value={nota} onChange={(e) => setNota(e.target.value)} data-testid="crm-nota" />
        </div>
        <div className="rt-campo">
          <label htmlFor="crm-prox">Próxima visita</label>
          <input id="crm-prox" className="in" type="date" min={maisDias(1)} value={proxima} onChange={(e) => setProxima(e.target.value)} data-testid="crm-proxima" />
          <span className="crm-dica">{sugerida ? `Padrão: pela frequência do cliente (${alvo.frequencia}) = ${dataBR(sugerida)}.` : "Sem frequência no cadastro: escolha uma data se quiser lembrar."}</span>
        </div>
      </div>
    </Sheet>
  );
}
