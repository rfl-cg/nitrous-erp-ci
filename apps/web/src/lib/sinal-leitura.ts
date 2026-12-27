// O sinal de uma leitura de código: agudo e uma vibração curta ao ler, grave e três toques ao errar. É o mesmo no leitor
// do catálogo, na contagem de estoque e nos moldes do celular. O som respeita o interruptor da tela; a vibração,
// «menos movimento».
import { reduzMovimento, vibrar } from "./midia";

// um contexto só: criar um a cada bipe esbarra no limite do navegador
let audio: AudioContext | null = null;

export function sinalDeLeitura(tipo: "ok" | "erro", som: boolean) {
  try {
    vibrar(tipo);
  } catch {
    // melhor-esforço: sem vibração
  }
  if (!som) return;
  try {
    audio ??= new AudioContext();
    void audio.resume();
    const osc = audio.createOscillator();
    const ganho = audio.createGain();
    osc.frequency.value = tipo === "ok" ? 1040 : 220;
    ganho.gain.value = 0.08;
    osc.connect(ganho).connect(audio.destination);
    osc.start();
    osc.stop(audio.currentTime + (tipo === "ok" ? 0.09 : 0.18));
  } catch {
    // melhor-esforço: sem áudio
  }
}

/** O pedido chegou ao sistema (CEL-05): duas notas que sobem e três toques curtos. A vibração respeita «menos movimento». */
export function sinalDeEnvio() {
  try {
    if (!reduzMovimento()) navigator.vibrate?.([35, 60, 45]);
  } catch {
    // melhor-esforço: sem vibração
  }
  try {
    audio ??= new AudioContext();
    void audio.resume();
    const ganho = audio.createGain();
    ganho.gain.value = 0.08;
    ganho.connect(audio.destination);
    [659.25, 987.77].forEach((hz, i) => {
      const osc = audio!.createOscillator();
      osc.frequency.value = hz;
      osc.connect(ganho);
      osc.start(audio!.currentTime + i * 0.11);
      osc.stop(audio!.currentTime + i * 0.11 + 0.14);
    });
  } catch {
    // melhor-esforço: sem áudio
  }
}
