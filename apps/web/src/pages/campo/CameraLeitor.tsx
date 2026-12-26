import { CameraSlash, Flashlight } from "@phosphor-icons/react";
import { useToast } from "../../ui/ui";
import type { useCamera } from "./useCamera";
import "./camera-leitor.css";

/**
 * A imagem da câmera do leitor de código (moldura, lanterna e aviso de câmera negada), alimentada pelo `useCamera`.
 * Usada na contagem de estoque (LX-08) e no leitor do código de barras do boleto (FIN-03).
 */
export function CameraLeitor({ cam, dica, testidVideo, testidSemCamera, testidLanterna, aviso }: { cam: ReturnType<typeof useCamera>; dica: string; testidVideo: string; testidSemCamera: string; testidLanterna?: string; aviso: string }) {
  const toast = useToast();
  return (
    <div className={`cp-lc-cam ${cam.semCamera ? "off" : ""}`}>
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
          <b>{cam.fase === "negada" ? "A câmera está bloqueada" : cam.fase === "inseguro" ? "A câmera pede conexão segura" : cam.fase === "sem-camera" ? "Não achamos uma câmera" : "Não deu para iniciar a leitura"}</b>
          <span>{aviso}</span>
          {cam.fase !== "inseguro" && cam.fase !== "sem-camera" && (
            <button type="button" className="btn" onClick={cam.tentarDeNovo}>
              Tentar de novo
            </button>
          )}
        </div>
      )}
    </div>
  );
}
