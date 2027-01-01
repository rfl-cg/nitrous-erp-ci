import { ArrowRight, Camera, Check, DeviceMobile, HandWaving, Lock, ShieldCheck, UploadSimple } from "@phosphor-icons/react";
import { useRef, useState } from "react";
import { msgErro } from "../../lib/erro";
import { iniciais } from "../../lib/format";
import { useUrlLocal } from "../../lib/imagem";
import { api } from "../../lib/session";
import { Button } from "../../ui/ui";
import { Corpo, Linha, primeiroNome, Rodape, type Ctx } from "./comum";
import "./finais.css";

/** Fluxo do convidado (§3): boas-vindas. A senha já foi criada pelo link do convite, por isso aparece feita. */
export function TelaConvite({ ctx }: { ctx: Ctx }) {
  const c = ctx.status.convite;
  const quem = c?.quem ? primeiroNome(c.quem) : "";
  return (
    <section className="cfg-scr" data-s="convite">
      <Corpo icone={<HandWaving className="ic" />}
        titulo={`Olá, ${primeiroNome(ctx.me.nome)}! ${quem ? `${quem} convidou você para` : "Você recebeu um convite para"} ${ctx.me.empresa}.`}
        lead={<>{c?.grupo && <>Seu grupo de acesso: <b>{c.grupo}</b>. </>}São {ctx.passos.length + 1} passos rápidos, uns 2 minutos.</>}>
        <ul className="cfg-stl" data-testid="cfg-convite-passos">
          <Linha id="senha" icone={<Lock className="ic" />} titulo="Sua senha"><span className="cfg-tag ok"><Check className="ic" weight="bold" />Concluído</span></Linha>
          <Linha id="foto" icone={<Camera className="ic" />} titulo="Sua foto" sub="Opcional" />
          <Linha id="proteger" icone={<ShieldCheck className="ic" />} titulo="Celular e código de entrada" />
          <Linha id="bolso" icone={<DeviceMobile className="ic" />} titulo="O app no celular" sub="Opcional" />
        </ul>
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" onClick={() => ctx.ir("foto")} data-testid="cfg-continuar">Começar<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}

/** Foto de quem está entrando (opcional): grava no cadastro de funcionário da própria pessoa. */
export function TelaFoto({ ctx }: { ctx: Ctx }) {
  const [foto, setFoto] = useState<File | null>(null);
  const url = useUrlLocal(foto);
  const [enviando, setEnviando] = useState(false);
  const [erro, setErro] = useState("");
  const camera = useRef<HTMLInputElement>(null);
  const arquivo = useRef<HTMLInputElement>(null);
  const tem = !!url || ctx.status.passos.some((p) => p.id === "foto" && p.estado === "feito");

  const enviar = async (f: File | undefined) => {
    if (!f || enviando) return;
    setErro("");
    setEnviando(true);
    try {
      await api.upload("/meu-perfil/foto", f, f.name, "PUT");
      setFoto(f);
    } catch (e) {
      setErro(msgErro(e, "A foto não foi enviada. Tente novamente."));
    } finally {
      setEnviando(false);
    }
  };
  const campo = (ref: typeof camera, testid: string, usarCamera?: boolean) => (
    <input ref={ref} type="file" accept="image/png,image/jpeg" capture={usarCamera ? "user" : undefined} hidden data-testid={testid}
      onChange={(e) => { void enviar(e.target.files?.[0]); e.target.value = ""; }} />
  );

  return (
    <section className="cfg-scr" data-s="foto">
      <Corpo icone={<Camera className="ic" />} titulo="Sua foto de perfil" lead="Aparece nos pedidos e na equipe, para identificar quem atendeu.">
        <div className="cfg-foto">
          <span className="pc">{url ? <img src={url} alt="Sua foto" data-testid="cfg-foto-img" /> : <span aria-hidden="true">{iniciais(ctx.me.nome)}</span>}</span>
          <div className="acts">
            <Button type="button" carregando={enviando} onClick={() => camera.current?.click()}><Camera className="ic" />Tirar foto</Button>
            <button type="button" className="btn ghost" disabled={enviando} onClick={() => arquivo.current?.click()}><UploadSimple className="ic" />Selecionar arquivo</button>
          </div>
          {campo(camera, "cfg-foto-camera", true)}
          {campo(arquivo, "cfg-foto-arquivo")}
        </div>
        {erro && <p className="cfg-err" role="alert">{erro}</p>}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(undefined, tem ? "feito" : "pulado")} data-testid="cfg-continuar">Continuar<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
