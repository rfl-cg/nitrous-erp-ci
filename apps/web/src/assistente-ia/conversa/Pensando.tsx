// IA-ESFORCO-62: enquanto o modelo raciocina não chega texto; o tempo correndo mostra que a resposta vem, e dá para parar.
import { Stop } from "@phosphor-icons/react";
import { useAgora } from "../../lib/agora";

export default function Pensando({ desde, rotulo, aoParar }: { desde: number; rotulo: string; aoParar: () => void }) {
  const agora = useAgora();
  return (
    <div className="pensando-ha">
      <span className="ponto" aria-hidden="true" />
      {/* os segundos ficam fora do leitor de tela: senão ele anunciaria a cada segundo */}
      <span role="status" data-testid="ia-status-ferramenta">{rotulo || "Pensando…"}</span>
      <span className="num" aria-hidden="true" data-testid="ia-pensando-tempo">{Math.max(0, Math.floor((agora - desde) / 1000))}{"\u00a0"}s</span>
      <button type="button" className="btn sm" onClick={aoParar} data-testid="ia-parar" aria-label="Parar a resposta"><Stop className="ic" weight="fill" />Parar</button>
    </div>
  );
}
