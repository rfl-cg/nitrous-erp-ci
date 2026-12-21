import { Eraser } from "@phosphor-icons/react";
import { useCallback, useEffect, useRef, useState } from "react";
import "./assinatura.css";

type Props = {
  /** Chamado ao fim de cada traço (e ao limpar): o PNG (data URL) ou `null` enquanto o quadro está vazio ou com pouca tinta. */
  onMudar: (png: string | null) => void;
  legenda?: string;
  desabilitado?: boolean;
};

const LARGURA = 800;
const ALTURA = 500;
/** Menos tinta que isto (pontos e extensão do traço) é um toque sem querer, não uma assinatura. */
const MIN_PONTOS = 8;
const MIN_EXTENSAO = 40;

/**
 * Quadro de assinatura (canvas, toque, caneta e mouse). Sempre fundo branco e traço escuro, para a imagem sair igual em qualquer tema.
 * Genérico: serve à assinatura do cliente no Modo vendedor (VC-07) e, depois, à entrega e à prova de visita.
 */
export function AssinaturaPad({ onMudar, legenda = "Assine com o dedo, dentro do quadro", desabilitado }: Props) {
  const ref = useRef<HTMLCanvasElement>(null);
  const tinta = useRef({ pontos: 0, extensao: 0, x: 0, y: 0, ativo: false, meio: { x: 0, y: 0 } });
  const [vazio, setVazio] = useState(true);

  const pintarFundo = useCallback(() => {
    const ctx = ref.current?.getContext("2d");
    if (!ctx) return;
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, LARGURA, ALTURA);
    ctx.strokeStyle = "#17160f";
    ctx.lineWidth = 4;
    ctx.lineCap = ctx.lineJoin = "round";
  }, []);
  useEffect(pintarFundo, [pintarFundo]);

  const ponto = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return { x: ((e.clientX - r.left) / r.width) * LARGURA, y: ((e.clientY - r.top) / r.height) * ALTURA };
  };

  const comeca = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (desabilitado) return;
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    const p = ponto(e);
    const t = tinta.current;
    t.ativo = true;
    t.x = t.meio.x = p.x;
    t.y = t.meio.y = p.y;
    t.pontos++;
    const ctx = e.currentTarget.getContext("2d")!;
    ctx.beginPath(); // um toque curto vira um ponto
    ctx.arc(p.x, p.y, 2, 0, Math.PI * 2);
    ctx.fillStyle = "#17160f";
    ctx.fill();
  };

  const move = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const t = tinta.current;
    if (!t.ativo) return;
    e.preventDefault();
    const ctx = e.currentTarget.getContext("2d")!;
    // eventos agrupados: o traço sai suave mesmo quando o aparelho entrega poucos pontos por segundo
    const lista = typeof e.nativeEvent.getCoalescedEvents === "function" ? e.nativeEvent.getCoalescedEvents() : [];
    const r = e.currentTarget.getBoundingClientRect();
    for (const ev of lista.length ? lista : [e.nativeEvent]) {
      const p = { x: ((ev.clientX - r.left) / r.width) * LARGURA, y: ((ev.clientY - r.top) / r.height) * ALTURA };
      const meio = { x: (t.x + p.x) / 2, y: (t.y + p.y) / 2 };
      ctx.beginPath();
      ctx.moveTo(t.meio.x, t.meio.y);
      ctx.quadraticCurveTo(t.x, t.y, meio.x, meio.y);
      ctx.stroke();
      t.extensao += Math.hypot(p.x - t.x, p.y - t.y);
      t.pontos++;
      t.x = p.x;
      t.y = p.y;
      t.meio = meio;
    }
  };

  const termina = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const t = tinta.current;
    if (!t.ativo) return;
    t.ativo = false;
    const ok = t.pontos >= MIN_PONTOS && t.extensao >= MIN_EXTENSAO;
    setVazio(!ok);
    onMudar(ok ? e.currentTarget.toDataURL("image/png") : null);
  };

  const limpar = () => {
    tinta.current = { pontos: 0, extensao: 0, x: 0, y: 0, ativo: false, meio: { x: 0, y: 0 } };
    pintarFundo();
    setVazio(true);
    onMudar(null);
  };

  return (
    <div className="assin">
      <div className={`assin-quadro ${desabilitado ? "off" : ""}`}>
        <span className="assin-x" aria-hidden>✕</span>
        <span className="assin-ln" aria-hidden />
        <canvas
          ref={ref}
          width={LARGURA}
          height={ALTURA}
          className="assin-canvas"
          role="img"
          aria-label="Quadro de assinatura"
          data-testid="assinatura-canvas"
          data-vazio={vazio}
          onPointerDown={comeca}
          onPointerMove={move}
          onPointerUp={termina}
          onPointerCancel={termina}
        />
        {vazio && <span className="assin-dica" aria-hidden>{legenda}</span>}
      </div>
      <button type="button" className="btn assin-limpar" onClick={limpar} disabled={vazio || desabilitado} data-testid="assinatura-limpar">
        <Eraser className="ic" />Limpar
      </button>
    </div>
  );
}
