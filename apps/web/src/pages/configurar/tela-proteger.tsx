import { ArrowRight, Check, DeviceMobile, Lock, ShieldCheck } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { celular } from "../../lib/celular";
import { duasEtapas } from "../../lib/duas-etapas";
import CelularModal from "../../shell/Celular";
import DuasEtapasModal from "../../shell/DuasEtapas";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Button, Spinner } from "../../ui/ui";
import { Corpo, Linha, Rodape, type Ctx } from "./comum";
import "../../ui/duas-etapas.css";
import "./finais.css";

/** 11 · Proteger sua conta: o celular verificado e o segundo fator, pelas mesmas janelas do menu do usuário. */
export function TelaProteger({ ctx }: { ctx: Ctx }) {
  const [janela, setJanela] = useState<"celular" | "codigo" | null>(null);
  const tel = useQuery({ queryKey: ["celular-estado"], queryFn: celular.estado, retry: false });
  const fa = useQuery({ queryKey: ["2fa-estado"], queryFn: duasEtapas.estado, retry: false });
  const verificado = !!tel.data?.verificado;
  const protegido = !!fa.data && (fa.data.ativada || fa.data.codigo_ativo);

  return (
    <section className="cfg-scr" data-s="proteger">
      <Corpo icone={<ShieldCheck className="ic" />} titulo="Proteja sua conta">
        <p className="cfg-why"><Lock className="ic" /><span>Caso a sua senha seja descoberta, o acesso ainda exigirá o seu celular, protegendo as vendas e o caixa da empresa.</span></p>
        {estadoDaLista(tel, false) === "erro" ? <ErroCarregar q={tel} oque="o seu celular" />
          : estadoDaLista(fa, false) === "erro" ? <ErroCarregar q={fa} oque="a proteção da sua conta" />
          : !tel.data || !fa.data ? <Spinner /> : (
          <ul className="cfg-stl" data-testid="cfg-protecao">
            <Linha id="celular" icone={<DeviceMobile className="ic" />} titulo="Seu celular" sub={verificado ? tel.data.numero : "Recebe códigos pelo WhatsApp e ajuda a recuperar a senha"}>
              {verificado && <span className="cfg-tag ok"><Check className="ic" weight="bold" />Verificado</span>}
              <button type="button" className={`btn sm${verificado ? " ghost" : ""}`} onClick={() => setJanela("celular")} data-testid="cfg-celular">{verificado ? "Alterar" : "Verificar"}</button>
            </Linha>
            <Linha id="codigo" icone={<Lock className="ic" />} titulo="Código de entrada" sub="App autenticador (mais seguro) ou código pelo WhatsApp">
              {protegido && <span className="cfg-tag ok"><Check className="ic" weight="bold" />Ativado</span>}
              <button type="button" className={`btn sm${protegido ? " ghost" : ""}`} onClick={() => setJanela("codigo")} data-testid="cfg-codigo">{protegido ? "Ajustar" : "Ativar"}</button>
            </Linha>
          </ul>
        )}
        <CelularModal open={janela === "celular"} onClose={() => { setJanela(null); void tel.refetch(); void fa.refetch(); }} />
        <DuasEtapasModal open={janela === "codigo"} onClose={() => { setJanela((j) => (j === "codigo" ? null : j)); void fa.refetch(); }} onCelular={() => setJanela("celular")} />
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} onClick={() => void ctx.continuar(undefined, protegido ? "feito" : "pulado")} data-testid="cfg-continuar">Continuar<ArrowRight className="ic arr" weight="bold" /></Button>
      </Rodape>
    </section>
  );
}
