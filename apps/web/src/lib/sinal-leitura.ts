// O sinal de uma leitura de código: agudo e uma vibração curta ao ler, grave e três toques ao errar. Saiu da contagem de
// estoque (CEL-02) para o celular usar o mesmo. O som respeita o interruptor da tela; a vibração, «menos movimento».
import { vibrar } from "./midia";

export function sinalDeLeitura(tipo: "ok" | "erro", som: boolean) {
  try {
    vibrar(tipo);
  } catch {
    // melhor-esforço: sem vibração
  }
  if (!som) return;
  try {
    const ctx = new AudioContext();
    const osc = ctx.createOscillator();
    const ganho = ctx.createGain();
    osc.frequency.value = tipo === "ok" ? 1040 : 220;
    ganho.gain.value = 0.08;
    osc.connect(ganho).connect(ctx.destination);
    osc.start();
    osc.stop(ctx.currentTime + (tipo === "ok" ? 0.09 : 0.18));
    osc.onended = () => void ctx.close();
  } catch {
    // melhor-esforço: sem áudio
  }
}
