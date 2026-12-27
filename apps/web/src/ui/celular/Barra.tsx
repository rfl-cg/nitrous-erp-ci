// A barra de baixo do celular (CEL-02), sempre encostada na borda: nunca uma pílula flutuando.
// - `BarraInferior`: os lugares do sistema (até cinco), em telas de lista e início. Quem vê o quê é de quem usa (CEL-01).
// - `RodapeTarefa`: dentro de uma tarefa, o total e o botão da ação tomam o lugar dela. O que falta aparece no próprio
//   botão, e tocar nele leva ao campo.
import type { Icon, IconWeight } from "@phosphor-icons/react";
import type { MouseEvent, ReactNode } from "react";
import { Button } from "../ui";
import type { Falta } from "./passos";
import "./celular.css";

export type Lugar = {
  id: string;
  rotulo: string;
  icone: Icon;
  aoTocar: () => void;
  /** Com endereço, o lugar é um link (abrir em outra aba continua funcionando). */
  href?: string;
  ativo?: boolean;
  /** O botão do meio, o que cria («Novo», «Vender», «Ler código»). */
  destaque?: boolean;
  /** Peso do ícone quando o lugar é o atual ou o destaque. Padrão `fill`; o ícone de Menu fica `regular`. */
  peso?: IconWeight;
  selo?: number;
};

function LugarDaBarra({ rotulo, icone: Icone, aoTocar, href, ativo, destaque, peso = "fill", selo }: Lugar) {
  const conteudo = (
    <span className="cel-lugar-in">
      <Icone aria-hidden="true" weight={ativo || destaque ? peso : "regular"} />
      <span className="cel-lugar-nome">{rotulo}</span>
      {selo ? <span className="cel-selo">{selo}</span> : null}
    </span>
  );
  const classe = `cel-lugar ${destaque ? "destaque" : ""}`;
  const nome = selo ? `${rotulo} (${selo})` : undefined; // o leitor de tela ouve a contagem separada do nome
  if (href === undefined)
    return (
      <button type="button" className={classe} aria-current={ativo ? "page" : undefined} aria-label={nome} onClick={aoTocar}>
        {conteudo}
      </button>
    );
  const seguir = (e: MouseEvent) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return; // o navegador abre em outra aba
    e.preventDefault();
    aoTocar();
  };
  return (
    <a className={classe} href={href} aria-current={ativo ? "page" : undefined} aria-label={nome} onClick={seguir}>
      {conteudo}
    </a>
  );
}

export function BarraInferior({ lugares, rotulo = "Principal" }: { lugares: readonly Lugar[]; rotulo?: string }) {
  return (
    <nav className="cel-barra" aria-label={rotulo}>
      {lugares.map((l) => (
        <LugarDaBarra key={l.id} {...l} />
      ))}
    </nav>
  );
}

export type AcaoPrincipal = {
  rotulo: string;
  /** Antes do rótulo («Vender», «Confirmar»); some enquanto houver pendência. */
  icone?: Icon;
  aoTocar: () => void;
  /** Gravando: o botão mostra o giro com `rotuloCarregando` e ignora novos toques. */
  carregando?: boolean;
  /** Padrão «Salvando…»; quando a ação é outra, diga qual («Enviando…»). */
  rotuloCarregando?: string;
  /** Enquanto houver pendência, o botão diz o que falta e leva até lá em vez de agir. */
  falta?: Falta | null;
};

/** A ação que fica à esquerda da principal («Voltar», «Recusar», «Enviar»). */
export type AcaoSecundaria = Pick<AcaoPrincipal, "rotulo" | "icone" | "aoTocar" | "carregando" | "rotuloCarregando">;

export type RodapeTarefaProps = {
  /** Total ou contagem ao lado do botão («Total», «R$ 979,90»). */
  resumo?: { rotulo: string; valor: string };
  /** Antes do principal, em contorno. */
  secundaria?: AcaoSecundaria;
  acao: AcaoPrincipal;
  /** Depois do principal: o botão «Mais ações» e outros só de ícone. */
  children?: ReactNode;
};

export function RodapeTarefa({ resumo, secundaria, acao, children }: RodapeTarefaProps) {
  const { falta, icone: Icone, carregando, rotuloCarregando = "Salvando…" } = acao;
  const IconeSec = secundaria?.icone;
  return (
    <div className="cel-rodape" data-testid="rodape-tarefa">
      {resumo && (
        <p className="cel-rodape-resumo">
          <span>{resumo.rotulo}</span>
          <strong>{resumo.valor}</strong>
        </p>
      )}
      {secundaria && (
        <Button type="button" className="cel-bt alto" carregando={secundaria.carregando} onClick={secundaria.aoTocar}>
          {!secundaria.carregando && IconeSec && <IconeSec aria-hidden="true" />}
          {secundaria.carregando ? (secundaria.rotuloCarregando ?? "Salvando…") : secundaria.rotulo}
        </Button>
      )}
      {/* sem `aria-disabled`: o botão funciona (leva ao campo) e o nome dele é a pendência */}
      <Button type="button" className="cel-bt primary alto" data-falta={falta ? "" : undefined} carregando={carregando} onClick={falta ? falta.ir : acao.aoTocar}>
        {!falta && !carregando && Icone && <Icone aria-hidden="true" />}
        {falta ? falta.texto : carregando ? rotuloCarregando : acao.rotulo}
      </Button>
      {children}
    </div>
  );
}
