// CEL-01: a conta da pessoa no celular — loja, empresa, tema, avisos, segurança e saída. Só existe no círculo do Menu.
import { ArrowsClockwise, Bell, Buildings, CaretRight, ChatCenteredDots, DeviceMobile, Laptop, LockKey, Moon, Question, ShieldCheck, SignOut, Sparkle, Storefront, Sun, TreeStructure, type Icon } from "@phosphor-icons/react";
import { lazy, Suspense, useState, type ReactNode } from "react";
import type { Me } from "../../lib/session";
import { Folha } from "../../ui/celular/Folha";
import { Secao } from "../../ui/celular/Secao";
import { SeletorTamanho } from "../SeletorTamanho";
import type { TamanhoTela } from "../tamanho-pref";
import { rotuloNaoLidas, useNovidades } from "../../ajuda/useNovidades";

const FolhaLojas = lazy(() => import("./FolhaLojas"));
const SeletorEmpresa = lazy(() => import("../SeletorEmpresa"));

export type AcoesDaConta = {
  onSenha: () => void;
  onDuasEtapas: () => void;
  onCelular: () => void;
  onIA?: () => void;
  onGrupo?: () => void;
  onAjuda: () => void;
  onReportar?: () => void;
  /** Sem isto (só Modo vendedor) a tela de sessões não abre. */
  onSessoes?: () => void;
  onAvisos?: () => void;
  /** Modo vendedor: buscar de novo o que fica guardado no aparelho. */
  atualizacao?: { resumo: string; aoTocar: () => void };
  onSair: () => void;
};

function Item({ icone: Icone, rotulo, valor, tom, aoTocar, testid, rotuloAcessivel, seta = true }: { icone: Icon; rotulo: string; valor?: ReactNode; tom?: "ok"; aoTocar: () => void; testid?: string; rotuloAcessivel?: string; seta?: boolean }) {
  return (
    <li className="cel-linha">
      <button type="button" className="cel-linha-alvo cs-linha" onClick={aoTocar} data-testid={testid} aria-label={rotuloAcessivel}>
        <Icone className="cs-linha-ic" aria-hidden="true" />
        <span className="cel-linha-texto">
          <span className="cel-linha-titulo">{rotulo}</span>
        </span>
        {valor && <span className={`cs-valor ${tom ? "cs-ok" : ""}`}>{valor}</span>}
        {seta && <CaretRight className="cel-seta" aria-hidden="true" />}
      </button>
    </li>
  );
}

export function CorpoDaConta({ me, tema, onTema, onLoja, tamanho, ...a }: AcoesDaConta & { me: Me | undefined; tema: string; onTema: (t: "light" | "dark") => void; onLoja: (id: string, nome: string) => void; tamanho?: TamanhoTela }) {
  const [folha, setFolha] = useState<"loja" | "tema" | null>(null);
  const { naoLidas } = useNovidades();
  const loja = me?.loja_atual;
  const variasLojas = (me?.lojas.length ?? 0) > 1;
  return (
    <>
      <ul className="cel-cartao cel-lista">
        {variasLojas ? (
          <Item icone={Storefront} rotulo="Loja" valor={loja?.nome} aoTocar={() => setFolha("loja")} testid="conta-loja" rotuloAcessivel={`Trocar de loja (atual: ${loja?.nome ?? "…"})`} />
        ) : (
          <li className="cel-linha">
            <span className="cel-linha-alvo cs-linha">
              <Storefront className="cs-linha-ic" aria-hidden="true" />
              <span className="cel-linha-texto">
                <span className="cel-linha-titulo">Loja</span>
              </span>
              <span className="cs-valor">{loja?.nome}</span>
            </span>
          </li>
        )}
        {(me?.empresas_grupo ?? 0) >= 2 && (
          <li className="cel-linha">
            <span className="cel-linha-alvo cs-linha">
              <Buildings className="cs-linha-ic" aria-hidden="true" />
              <span className="cel-linha-texto">
                <span className="cel-linha-titulo">Empresa</span>
                <span className="cel-linha-sec">{me?.empresa}</span>
              </span>
              <Suspense fallback={null}>
                <SeletorEmpresa empresa={me?.empresa} />
              </Suspense>
            </span>
          </li>
        )}
        <Item icone={tema === "dark" ? Moon : Sun} rotulo="Tema" valor={tema === "dark" ? "Escuro" : "Claro"} aoTocar={() => setFolha("tema")} testid="conta-tema" />
        {a.onAvisos && <Item icone={Bell} rotulo="Avisos" aoTocar={a.onAvisos} testid="conta-avisos" />}
        {a.atualizacao && <Item icone={ArrowsClockwise} rotulo="Atualizar dados" valor={a.atualizacao.resumo} aoTocar={a.atualizacao.aoTocar} testid="conta-atualizar" seta={false} />}
        {/* só aparece num aparelho cuja janela chega a 768 px: no celular em pé a opção não existe (CEL-01) */}
        {tamanho && (
          <li className="cel-linha">
            <span className="cel-linha-alvo cs-linha">
              <label className="cel-linha-texto" htmlFor="cs-tamanho">
                <span className="cel-linha-titulo">Tamanho da tela</span>
              </label>
              <SeletorTamanho tam={tamanho} id="cs-tamanho" data-testid="gaveta-tamanho-tela" />
            </span>
          </li>
        )}
      </ul>

      <Secao titulo="Segurança">
        <ul className="cel-cartao cel-lista">
          <Item icone={LockKey} rotulo="Alterar senha" aoTocar={a.onSenha} testid="gaveta-trocar-senha" />
          <Item icone={ShieldCheck} rotulo="Verificação em duas etapas" valor={me?.duas_etapas ? "Ativada" : "Desativada"} tom={me?.duas_etapas ? "ok" : undefined} aoTocar={a.onDuasEtapas} testid="gaveta-duas-etapas" />
          {a.onSessoes && <Item icone={Laptop} rotulo="Aparelhos e sessões" aoTocar={a.onSessoes} testid="gaveta-sessoes" />}
          <Item icone={DeviceMobile} rotulo="Celular e códigos" aoTocar={a.onCelular} testid="gaveta-celular" />
        </ul>
      </Secao>

      <Secao titulo="Outras opções">
        <ul className="cel-cartao cel-lista">
          {a.onIA && <Item icone={Sparkle} rotulo="IA: uso e histórico" aoTocar={a.onIA} testid="gaveta-minha-ia" />}
          {a.onGrupo && <Item icone={TreeStructure} rotulo="Grupo econômico" aoTocar={a.onGrupo} testid="gaveta-grupo-economico" />}
          <Item icone={Question} rotulo="Ajuda" valor={naoLidas > 0 ? rotuloNaoLidas(naoLidas) : undefined} aoTocar={a.onAjuda} testid="gaveta-ajuda" />
          {a.onReportar && <Item icone={ChatCenteredDots} rotulo="Reportar problema" aoTocar={a.onReportar} testid="gaveta-reportar" />}
        </ul>
      </Secao>

      <ul className="cel-cartao cel-lista cs-sair">
        <Item icone={SignOut} rotulo="Sair da conta" aoTocar={a.onSair} testid="gaveta-sair" seta={false} />
      </ul>

      {folha === "loja" && (
        <Suspense fallback={null}>
          <FolhaLojas aberta me={me} onFechar={() => setFolha(null)} onLoja={onLoja} />
        </Suspense>
      )}
      <Folha aberta={folha === "tema"} titulo="Tema" onFechar={() => setFolha(null)}>
        <ul className="cel-acoes">
          {(
            [
              ["light", "Claro", Sun],
              ["dark", "Escuro", Moon],
            ] as const
          ).map(([valor, rotulo, Icone]) => (
            <li key={valor}>
              <button
                type="button"
                aria-pressed={(tema === "dark") === (valor === "dark")}
                aria-label={`Tema ${rotulo.toLowerCase()}`}
                onClick={() => {
                  onTema(valor);
                  setFolha(null);
                }}
              >
                <Icone aria-hidden="true" />
                <span>{rotulo}</span>
              </button>
            </li>
          ))}
        </ul>
      </Folha>
    </>
  );
}
