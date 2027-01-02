import { useState } from "react";
import { get, put } from "../api";
import { Card, Chip, Estado, useCarga, useToast } from "../ui";
import { ModalMotivo } from "./motivo";
import type { CadastroPublico } from "./vendas.tipos";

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

/** CD-40: abre e fecha o cadastro de empresa nova. O ambiente do servidor é o teto: fechado lá, a chave daqui não abre. */
export function CadastroPublicoCard() {
  const c = useCarga(() => get<CadastroPublico>("/plataforma/cadastro-publico"), []);
  const [pedindo, setPedindo] = useState(false);
  const toast = useToast();
  return (
    <Card titulo="Cadastro público de empresas">
      <Estado c={c} linhas={2}>{(d) => (
        <>
          <p><Chip tom={d.aberto ? "ok" : "warn"}>{d.aberto ? "Aberto" : "Fechado"}</Chip></p>
          <p className="note">
            {!d.servidor_permite
              ? "A configuração do servidor mantém o cadastro fechado. A chave do console não o abre."
              : d.aberto ? "Qualquer pessoa pode cadastrar uma empresa nova na tela de entrada." : "O cadastro foi fechado pelo console. Empresas novas entram apenas pelo console."}
          </p>
          <button className="btn sm" disabled={!d.servidor_permite} onClick={() => setPedindo(true)}>{d.chave_do_console ? "Fechar cadastro público" : "Abrir cadastro público"}</button>
          {pedindo ? (
            <ModalMotivo id="m-cadastro-publico" titulo={d.chave_do_console ? "Fechar o cadastro público" : "Abrir o cadastro público"}
              botao={d.chave_do_console ? "Fechar cadastro público" : "Abrir cadastro público"} perigo={d.chave_do_console}
              texto={d.chave_do_console ? "A tela de entrada deixa de oferecer o cadastro e o servidor recusa empresas novas." : "A tela de entrada volta a oferecer o cadastro de empresa."}
              fechar={() => setPedindo(false)}
              aoConfirmar={async (motivo) => {
                await put("/plataforma/cadastro-publico", { aberto: !d.chave_do_console, motivo });
                toast(d.chave_do_console ? "Cadastro público fechado" : "Cadastro público aberto");
                setPedindo(false);
                c.recarregar();
              }} />
          ) : null}
        </>
      )}</Estado>
    </Card>
  );
}
