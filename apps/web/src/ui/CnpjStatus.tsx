import { CheckCircle, Info, Warning } from "@phosphor-icons/react";
import { ehSemPermissao } from "../lib/erro";
import type { ReactNode } from "react";
import type { EstadoConsulta } from "../lib/auto-consulta";
import { mensagemErroCNPJ, normalizarReceita, type EmpresaReceita } from "../lib/consulta-cnpj-mapa";
import "./cnpj-status.css";

/**
 * A linha do campo de CNPJ que se consulta sozinho (CNPJ-62): buscando, encontrado, situação diferente de ATIVA ou falha com «Buscar de novo».
 * Fica sempre na tela (com a `dica` enquanto não há consulta) para o formulário não pular, e anuncia a mudança ao leitor de tela sem tirar o foco.
 * Quem não tem a permissão de consulta não vê aviso: digita à mão.
 */
export function CnpjStatus({ estado, onBuscarDeNovo, dica, comCartao, mantido }: {
  estado: EstadoConsulta<EmpresaReceita>;
  onBuscarDeNovo: () => void;
  dica?: ReactNode;
  /** O cartão logo abaixo já mostra a busca e o achado: a linha fica só para o leitor de tela. */
  comCartao?: boolean;
  /** O registro já gravado não foi trocado pelo que a consulta achou: diz isso e como trocar. */
  mantido?: string;
}) {
  const semPermissao = estado.fase === "falha" && ehSemPermissao(estado.erro);
  let conteudo: ReactNode = dica;
  let tom = "";
  if (estado.fase === "buscando") {
    conteudo = (
      <>
        <span className="spinner" aria-hidden="true" /> Buscando na Receita…
      </>
    );
  } else if (estado.fase === "achou") {
    const r = normalizarReceita(estado.dados);
    tom = r.alerta || mantido ? "alerta" : "ok";
    conteudo = r.alerta ? (
      <>
        <Warning weight="fill" /> <span className="nome">CNPJ com situação {r.situacao}. Confira antes de salvar.</span>
      </>
    ) : mantido ? (
      <>
        <Info /> <span className="nome">Empresa encontrada: {r.razao_social}. Os dados que já estavam aqui foram mantidos. {mantido}</span>
      </>
    ) : (
      <>
        <CheckCircle weight="fill" /> <span className="nome">Empresa encontrada: {r.razao_social}</span>
      </>
    );
  } else if (estado.fase === "falha" && !semPermissao) {
    tom = "alerta";
    conteudo = (
      <>
        <Info /> <span className="nome">{mensagemErroCNPJ(estado.erro)}</span>
        <button type="button" className="btn sm" onClick={onBuscarDeNovo} data-testid="cnpj-de-novo">
          Buscar de novo
        </button>
      </>
    );
  }
  const soLeitor = comCartao && (estado.fase === "buscando" || tom === "ok");
  return (
    <div className={`cnpj-status ${tom}${soLeitor ? " so-leitor" : ""}`.trim()} aria-live="polite" data-testid="cnpj-status">
      {conteudo}
    </div>
  );
}

/** O CNPJ digitado já tem cadastro na empresa: oferece escolhê-lo em vez de repetir os dados (CNPJ-62). */
export function JaCadastrado({ papel, nome, onUsar }: { papel: string; nome: string; onUsar: () => void }) {
  return (
    <p className="nota-duplicado" role="status" data-testid="documento-duplicado">
      Já existe {papel} com este documento: {nome}.
      <button type="button" className="btn sm" onClick={onUsar}>
        Usar este cadastro
      </button>
    </p>
  );
}
