import { useState } from "react";
import { get, put } from "../api";
import { Card, Chip, Estado, useCarga, useToast } from "../ui";
import { ModalMotivo } from "./motivo";

type CadastroPlanos = { ligado: boolean; planos_prontos: number };

/** SAAS-04: liga e desliga a escolha do plano no cadastro público. Entra na tela «Planos» (uma linha, junto com o SAAS-01B). */
export function CadastroPlanosCard({ classe = "s4" }: { classe?: string }) {
  const c = useCarga(() => get<CadastroPlanos>("/plataforma/cadastro-planos"), []);
  const [pedindo, setPedindo] = useState(false);
  const toast = useToast();
  return (
    <Card classe={classe} titulo="Plano no cadastro público">
      <Estado c={c} linhas={2}>{(d) => (
        <>
          <p><Chip tom={d.ligado ? "ok" : ""} apagado={!d.ligado}>{d.ligado ? "Ativado" : "Desativado"}</Chip></p>
          <p className="note">
            {d.ligado ? "A empresa nova seleciona o plano, os serviços e a forma de cobrança no cadastro. Nada é cobrado." : "O cadastro não pergunta o plano."}
            {!d.ligado && d.planos_prontos === 0 ? " Para ativar, informe o preço de ao menos um plano visível no cadastro." : ""}
          </p>
          <button className="btn sm" disabled={!d.ligado && d.planos_prontos === 0} onClick={() => setPedindo(true)}>{d.ligado ? "Desativar" : "Ativar"}</button>
          {pedindo ? (
            <ModalMotivo id="m-cadastro-planos" titulo={d.ligado ? "Desativar o plano no cadastro" : "Ativar o plano no cadastro"} botao={d.ligado ? "Desativar" : "Ativar"}
              texto={d.ligado ? "O cadastro volta a não perguntar o plano." : "Os preços dos planos visíveis passam a aparecer no cadastro público."}
              fechar={() => setPedindo(false)}
              aoConfirmar={async (motivo) => {
                await put("/plataforma/cadastro-planos", { ligado: !d.ligado, motivo });
                toast(d.ligado ? "Plano no cadastro desativado" : "Plano no cadastro ativado");
                setPedindo(false);
                c.recarregar();
              }} />
          ) : null}
        </>
      )}</Estado>
    </Card>
  );
}
