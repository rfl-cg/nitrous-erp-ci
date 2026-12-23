import { useEffect, useRef, useState } from "react";
import { criarDetector } from "./detector";

// A câmera e a leitura contínua dos quadros do leitor de código (mesma lógica do LeitorCodigo do VC-09, em um hook para a contagem de estoque, LX-08).
// A câmera fica ligada enquanto `ativa`; o mesmo valor só vale de novo depois de `repetirApos` (2 s por padrão: a câmera enxerga o código muitas vezes por segundo).
// Com `repetirApos: 0` cada quadro lido chama `aoLer`, e quem chama cuida da repetição (o LeitorCodigo, que já se protege com `ocupado`).

export type FaseCamera = "iniciando" | "lendo" | "negada" | "sem-camera" | "inseguro" | "erro";
type FaixaTocha = MediaTrackCapabilities & { torch?: boolean };

export function useCamera(ativa: boolean, aoLer: (valor: string) => void, pausado: { current: boolean }, opcoes?: { repetirApos?: number }) {
  const repetirApos = opcoes?.repetirApos ?? 2000;
  const [fase, setFase] = useState<FaseCamera>("iniciando");
  const [tentativa, setTentativa] = useState(0);
  const [lanterna, setLanterna] = useState<boolean | null>(null); // null: o aparelho não tem
  const video = useRef<HTMLVideoElement>(null);
  const trilha = useRef<MediaStreamTrack | null>(null);
  const ultimo = useRef({ c: "", t: 0 });
  const aoLerRef = useRef(aoLer);
  aoLerRef.current = aoLer;
  const repetirAposRef = useRef(repetirApos);
  repetirAposRef.current = repetirApos;

  useEffect(() => {
    if (!ativa) return;
    if (!navigator.mediaDevices?.getUserMedia) {
      setFase("inseguro");
      return;
    }
    let vivo = true;
    let stream: MediaStream | undefined;
    let timer: number | undefined;
    setFase("iniciando");
    void (async () => {
      try {
        stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: "environment" }, width: { ideal: 1280 }, height: { ideal: 720 } }, audio: false });
        if (!vivo) return stream.getTracks().forEach((t) => t.stop());
        const t = stream.getVideoTracks()[0];
        trilha.current = t;
        setLanterna((t.getCapabilities?.() as FaixaTocha | undefined)?.torch ? false : null);
        const v = video.current!;
        v.srcObject = stream;
        await v.play().catch(() => undefined); // melhor-esforço: se o vídeo não tocar, o quadro não anda e a leitura não acha código; a pessoa segue com o campo de digitar o código (e o leitor Bluetooth)
        const detector = await criarDetector();
        if (!vivo) return;
        setFase("lendo");
        const volta = async () => {
          if (!vivo) return;
          if (!pausado.current && v.readyState >= 2) {
            try {
              const achados = await detector.detect(v);
              const valor = achados[0]?.rawValue;
              if (vivo && valor) {
                const agora = Date.now();
                if (repetirAposRef.current <= 0 || valor !== ultimo.current.c || agora - ultimo.current.t >= repetirAposRef.current) aoLerRef.current(valor);
                ultimo.current = { c: valor, t: agora };
              }
            } catch {
              // melhor-esforço: quadro ruim: o próximo resolve
            }
          }
          timer = window.setTimeout(() => void volta(), 180);
        };
        void volta();
      } catch (x) {
        if (!vivo) return;
        const nome = (x as { name?: string }).name;
        setFase(nome === "NotAllowedError" || nome === "SecurityError" ? "negada" : nome === "NotFoundError" || nome === "OverconstrainedError" || nome === "DevicesNotFoundError" ? "sem-camera" : "erro");
      }
    })();
    return () => {
      vivo = false;
      window.clearTimeout(timer);
      stream?.getTracks().forEach((t) => t.stop());
      trilha.current = null;
    };
  }, [ativa, tentativa, pausado]);

  const alternarLanterna = async (): Promise<boolean> => {
    const liga = !lanterna;
    try {
      await trilha.current?.applyConstraints({ advanced: [{ torch: liga } as MediaTrackConstraintSet] });
      setLanterna(liga);
      return true;
    } catch {
      // melhor-esforço: lanterna não suportada pelo aparelho/câmera: quem chama recebe false e o botão não liga
      return false;
    }
  };
  return { video, fase, lanterna, alternarLanterna, tentarDeNovo: () => setTentativa((n) => n + 1), semCamera: fase === "negada" || fase === "sem-camera" || fase === "inseguro" || fase === "erro" };
}
