// A imagem da câmera do leitor de código (moldura, lanterna e aviso de câmera indisponível), alimentada pelo `useCamera`.
// Veio de `pages/campo/CameraLeitor.tsx` (CEL-02): a contagem de estoque (LX-08), o leitor do campo (VC-09), o código de
// barras do boleto (FIN-03) e o `Leitor` do celular usam este. O hook e o detector seguem em `pages/campo`, onde o
// service worker do Modo vendedor os guarda para funcionar sem sinal (vite.config.ts, `doCampo`).
import { CameraSlash, Flashlight } from "@phosphor-icons/react";
import type { FaseCamera, useCamera } from "../../pages/campo/useCamera";
import { useToast } from "../ui";
import "./visor-da-camera.css";

/** Os títulos de cada falha da câmera; quem já usava o leitor continua com estes. */
const TITULOS: Partial<Record<FaseCamera, string>> = {
  negada: "A câmera está bloqueada",
  inseguro: "A câmera exige conexão segura",
  "sem-camera": "Nenhuma câmera encontrada",
  erro: "Não foi possível iniciar a leitura",
};

export function VisorDaCamera({ cam, dica, testidVideo, testidSemCamera, testidLanterna, aviso, titulos = TITULOS, rotuloTentar = "Tentar novamente", compacto }: { cam: ReturnType<typeof useCamera>; dica: string; testidVideo: string; testidSemCamera: string; testidLanterna?: string; aviso: string; titulos?: Partial<Record<FaseCamera, string>>; rotuloTentar?: string; compacto?: boolean }) {
  const toast = useToast();
  return (
    <div className={`cp-lc-cam ${cam.semCamera ? "off" : ""} ${compacto ? "compacto" : ""}`}>
      <video ref={cam.video} muted playsInline aria-label="Imagem da câmera" data-testid={testidVideo} />
      {cam.fase === "lendo" && (
        <>
          <span className="cp-lc-fr" aria-hidden="true" />
          <span className="cp-lc-dica">{dica}</span>
        </>
      )}
      {cam.fase === "iniciando" && <span className="cp-lc-dica">Abrindo a câmera…</span>}
      {cam.lanterna !== null && !cam.semCamera && (
        <button type="button" className={`cp-lc-lan ${cam.lanterna ? "on" : ""}`} aria-pressed={cam.lanterna} aria-label="Lanterna" data-testid={testidLanterna} onClick={() => void cam.alternarLanterna().then((ok) => !ok && toast("Não foi possível acender a lanterna", "erro"))}>
          <Flashlight className="ic" weight={cam.lanterna ? "fill" : "regular"} />
        </button>
      )}
      {cam.semCamera && (
        <div className="cp-lc-msg" role="alert" data-testid={testidSemCamera}>
          <CameraSlash className="ic" />
          <b>{titulos[cam.fase]}</b>
          <span>{aviso}</span>
          {cam.fase !== "inseguro" && cam.fase !== "sem-camera" && (
            <button type="button" className="btn" onClick={cam.tentarDeNovo}>
              {rotuloTentar}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
