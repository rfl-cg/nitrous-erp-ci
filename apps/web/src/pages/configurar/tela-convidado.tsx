import { ArrowRight, Camera, Check, DeviceMobile, HandWaving, Lock, ShieldCheck, UploadSimple } from "@phosphor-icons/react";
import { useRef, useState } from "react";
import { msgErro } from "../../lib/erro";
import { useUrlLocal } from "../../lib/imagem";
import { api } from "../../lib/session";
import { Button } from "../../ui/ui";
import { Corpo, Linha, Rodape, type Ctx } from "./comum";
import "./finais.css";

const primeiroNome = (nome: string) => nome.trim().split(/\s+/)[0] ?? "";

/** Fluxo do convidado (§3): boas-vindas. A senha já foi criada pelo link do convite, por isso aparece feita. */
export function TelaConvite({ ctx }: { ctx: Ctx }) {
  const c = ctx.status.convite;
  const quem = c?.quem ? primeiroNome(c.quem) : "";
  return (
    <section className="cfg-scr" data-s="convite">
      <Corpo icone={<HandWaving className="ic" />}
        titulo={`Olá, ${primeiroNome(ctx.me.nome)}! ${quem ? `${quem} chamou você para` : "Você foi chamado para"} ${ctx.me.empresa}.`}
        lead={<>{c?.grupo && <>Você entra no grupo <b>{c.grupo}</b>. </>}São {ctx.passos.length + 1} passos rápidos, uns 2 minutos.</>}>
        <ul className="cfg-stl" data-testid="cfg-convite-passos">
          <Linha id="senha" icone={<Lock className="ic" />} titulo="Sua senha"><span className="cfg-tag ok"><Check className="ic" weight="bold" />Feito</span></Linha>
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
  const iniciais = ctx.me.nome.trim().split(/\s+/).map((p) => p[0]).filter(Boolean).slice(0, 2).join("").toUpperCase();

  const enviar = async (f: File | undefined) => {
    if (!f || enviando) return;
    setErro("");
    setEnviando(true);
    try {
      await api.upload("/meu-perfil/foto", f, f.name, "PUT");
      setFoto(f);
    } catch (e) {
      setErro(msgErro(e, "A foto não foi enviada. Tente de novo."));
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
      <Corpo icone={<Camera className="ic" />} titulo="Uma foto sua?" lead="Aparece nos pedidos e na equipe, para todo mundo saber quem atendeu.">
        <div className="cfg-foto">
          <span className="pc">{url ? <img src={url} alt="Sua foto" data-testid="cfg-foto-img" /> : <span aria-hidden="true">{iniciais}</span>}</span>
          <div className="acts">
            <Button type="button" carregando={enviando} onClick={() => camera.current?.click()}><Camera className="ic" />Tirar foto</Button>
            <button type="button" className="btn ghost" disabled={enviando} onClick={() => arquivo.current?.click()}><UploadSimple className="ic" />Escolher arquivo</button>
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
