import { ArrowRight, Check, DeviceMobile, DownloadSimple, Export } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { iniciarPwa, instalarApp, usePwa } from "../../lib/offline/pwa";
import { casa } from "../../lib/midia";
import { pushSuportado } from "../../lib/push";
import { api } from "../../lib/session";
import { ErroApoio } from "../../ui/ErroCarregar";
import { useModoUI } from "../../shell/modo-ui";
import { QR } from "../../ui/QR";
import { Button, Modal } from "../../ui/ui";
import { PushPreferencias } from "../PushPreferencias";
import { Corpo, Rodape, type Ctx } from "./comum";
import "../notificacoes-pagina.css";
import "./finais.css";

type Sistema = "android" | "ios";

/** 12 · No seu bolso: instalar o app (PWA) e, onde o servidor e o aparelho aceitam, os avisos pelas preferências de sempre. */
export function TelaBolso({ ctx }: { ctx: Ctx }) {
  const [sistema, setSistema] = useState<Sistema>(() => (/iPhone|iPad/.test(navigator.userAgent) ? "ios" : "android"));
  const [avisos, setAvisos] = useState(false);
  const pwa = usePwa();
  const computador = useModoUI() === "desktop";
  useEffect(() => iniciarPwa(), []);
  // a mesma chave das preferências: ligar lá aparece aqui na hora
  const push = useQuery({ queryKey: ["notificacoes", "push"], queryFn: () => api.call(api.client.GET("/notificacoes/push")), retry: false });
  const temAvisos = !!push.data?.ativo && pushSuportado();
  const comAparelho = !!push.data?.aparelhos.length;
  // sem aviso push (desligado no servidor ou sem suporte), o passo termina pelo app instalado ou pelo «Já instalei»
  const [marcou, setMarcou] = useState(false);
  const instalado = marcou || casa("(display-mode: standalone)") || (navigator as Navigator & { standalone?: boolean }).standalone === true;
  const feito = comAparelho || instalado || ctx.status.passos.some((p) => p.id === "bolso" && p.estado === "feito");
  const endereco = `${window.location.origin}/configurar?passo=bolso`;

  return (
    <section className="cfg-scr" data-s="bolso">
      <Corpo icone={<DeviceMobile className="ic" />} titulo="O Nitrous no seu bolso" lead="Instale como aplicativo: abertura em um toque, tela cheia e avisos de vendas.">
        <div className="cfg-seg" role="group" aria-label="Sistema do celular">
          {(["android", "ios"] as const).map((s) => <button key={s} type="button" aria-pressed={sistema === s} onClick={() => setSistema(s)}>{s === "android" ? "Android" : "iPhone"}</button>)}
        </div>
        <div className="cfg-bolso">
          <div>
            <ol className="cfg-passos" data-testid="cfg-instalar-passos">
              {computador && <li className="cfg-so-qr"><span>Aponte a câmera do {sistema === "ios" ? "iPhone" : "celular"} para o código ao lado</span></li>}
              {sistema === "android" ? (
                <>
                  <li><span>No Chrome, abra o menu e toque em <b>Instalar app</b></span></li>
                  <li><span>Confirme em <b>Instalar</b>. O ícone aparece na tela inicial</span></li>
                </>
              ) : (
                <>
                  <li><span>No Safari, toque em <Export className="ic" /> <b>Compartilhar</b></span></li>
                  <li><span>Selecione <b>Adicionar à Tela de Início</b> e toque em <b>Adicionar</b></span></li>
                </>
              )}
            </ol>
            <div className="cfg-instalei">
              {!computador && pwa.instalavel && <Button type="button" onClick={() => void instalarApp().then((r) => r === "accepted" && setMarcou(true))} data-testid="cfg-instalar"><DownloadSimple className="ic" />Instalar agora</Button>}
              {instalado
                ? <span className="cfg-tag ok"><Check className="ic" weight="bold" />App instalado</span>
                : <button type="button" className="btn ghost sm" onClick={() => setMarcou(true)} data-testid="cfg-instalei">Aplicativo instalado</button>}
            </div>
            {temAvisos && (
              <div className="cfg-swrow">
                <span className="t"><b>Avisos neste aparelho</b><small>Selecione os avisos desejados</small></span>
                {comAparelho && <span className="cfg-tag ok"><Check className="ic" weight="bold" />Ativados</span>}
                <button type="button" className={`btn sm${comAparelho ? " ghost" : ""}`} onClick={() => setAvisos(true)} data-testid="cfg-avisos">{comAparelho ? "Ajustar" : "Permitir"}</button>
              </div>
            )}
          </div>
          {computador && <div className="cfg-qrbox"><QR texto={endereco} tamanho={150} alt="QR code para abrir no celular" />{window.location.host}</div>}
        </div>
        <ErroApoio consultas={[[push, "os avisos deste aparelho"]]} />
        <Modal open={avisos} onClose={() => { setAvisos(false); void push.refetch(); }} title="Avisos neste aparelho">
          <PushPreferencias />
        </Modal>
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(undefined, feito ? "feito" : "pulado")} data-testid="cfg-continuar">Continuar<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
