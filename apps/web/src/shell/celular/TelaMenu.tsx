// CEL-01: o Menu do celular (busca, telas recentes, módulos) e as subcategorias de um módulo. A lista é a de `modules.ts`,
// na ordem do computador; cada pessoa vê só o que pode abrir.
import { CaretRight, MagnifyingGlass, Sparkle, type Icon } from "@phosphor-icons/react";
import type { MouseEvent, ReactNode } from "react";
import { Secao } from "../../ui/celular/Secao";
import { useCan } from "../../lib/session";
import { itemAtivo } from "../menu-regras";
import { gruposVisiveis, modulos, nomeCompleto, type Modulo, type Sub } from "../modules";
import { useServicos } from "../servicos";
import { destinoDoItem } from "../servicos-regras";
import { NAO_INCLUIDO, Trava } from "../Trava";
import { modulosDoMenu } from "./barra-regras";
import type { TelaRecente } from "./telas-recentes";

export type Ir = (to: string, search?: Record<string, string>) => void;

const endereco = (to: string, search?: Record<string, string>) => (search ? `${to}?${new URLSearchParams(search)}` : to);

/** Um link que o roteador abre; com Ctrl ou botão do meio segue como link comum. */
export function Elo({ to, search, ir, className, children, ...resto }: { to: string; search?: Record<string, string>; ir: Ir; className: string; children: ReactNode; "aria-label"?: string; "data-testid"?: string; "aria-current"?: "page" }) {
  const seguir = (e: MouseEvent) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    ir(to, search);
  };
  return (
    <a {...resto} className={className} href={endereco(to, search)} onClick={seguir}>
      {children}
    </a>
  );
}

/** Linha de tela (o desenho da `Linha` dos moldes), com o nome completo para o leitor de tela. */
export function LinhaDeTela({ rotulo, nome, to, search, ir, icone: Icone, situacao, testid, atual, travado }: { rotulo: string; nome?: string; to: string; search?: Record<string, string>; ir: Ir; icone?: Icon; situacao?: string; testid?: string; atual?: boolean; travado?: boolean }) {
  return (
    <li className="cel-linha">
      <Elo to={to} search={search} ir={ir} className="cel-linha-alvo cs-linha" aria-label={nome && travado ? `${nome}, ${NAO_INCLUIDO}` : nome} data-testid={testid} aria-current={atual ? "page" : undefined}>
        {Icone && <Icone className="cs-linha-ic" aria-hidden="true" />}
        <span className="cel-linha-texto">
          <span className="cel-linha-titulo">{rotulo}</span>
        </span>
        {situacao && <span className="cel-situacao" data-tom="neutro">{situacao}</span>}
        {travado && <Trava />}
        <CaretRight className="cel-seta" aria-hidden="true" />
      </Elo>
    </li>
  );
}

/** As telas guardadas que a pessoa ainda pode abrir, com o nome que o menu dá hoje. */
function recentesVisiveis(can: (p: string) => boolean, recentes: readonly TelaRecente[]) {
  const visiveis = modulos.map((m) => ({ ...m, grupos: gruposVisiveis(can, m) }));
  return recentes.flatMap((r) => {
    const s: Sub | undefined = itemAtivo(visiveis, r.to, r.search)?.item;
    return s && s.to === r.to ? [s] : [];
  });
}

export function CorpoDoMenu({ ir, onModulo, onBusca, onAssistente, recentes, extra, soVendedor }: { ir: Ir; onModulo: (m: Modulo) => void; onBusca?: () => void; onAssistente?: () => void; recentes: readonly TelaRecente[]; extra?: ReactNode; /** Acesso só ao Modo vendedor: as telas do ERP não abrem, então os módulos não aparecem. */ soVendedor?: boolean }) {
  const can = useCan();
  const telas = soVendedor ? [] : recentesVisiveis(can, recentes).slice(0, 3);
  const lista = soVendedor ? [] : modulosDoMenu(can, modulos);
  const { travaDe } = useServicos();
  const botaoDoModulo = (m: Modulo) => {
    const Icone = m.icon;
    return (
      <li key={m.id}>
        <button type="button" className="cs-mod" onClick={() => onModulo(m)}>
          <Icone aria-hidden="true" />
          <span>{m.label}</span>
        </button>
      </li>
    );
  };
  return (
    <>
      {onBusca && (
        <button type="button" className="cs-busca" onClick={onBusca} data-testid="menu-busca">
          <MagnifyingGlass aria-hidden="true" />
          <span>Tela, cliente, produto ou nota</span>
        </button>
      )}
      {telas.length > 0 && (
        <Secao titulo="Telas recentes">
          <ul className="cs-pilulas">
            {telas.map((s) => {
              const trava = travaDe(s); // SAAS-03
              return (
                <li key={s.to + s.label}>
                  <Elo to={trava ? `/servicos/${trava}` : s.to} search={trava ? { tela: destinoDoItem(s) } : s.search} ir={ir} className="cs-pilula">
                    {nomeCompleto(s)}
                    {trava && <Trava />}
                  </Elo>
                </li>
              );
            })}
          </ul>
        </Secao>
      )}
      {(lista.length > 0 || onAssistente) && <Secao titulo={soVendedor ? "Ferramentas" : "Módulos"}>
        <ul className="cel-cartao cs-grade" data-testid="menu-modulos">
          {/* «Assistente» antes de «Configurações», como no desenho */}
          {lista.filter((m) => m.id !== "config").map(botaoDoModulo)}
          {onAssistente && (
            <li>
              <button type="button" className="cs-mod" onClick={onAssistente} data-testid="menu-assistente">
                <Sparkle aria-hidden="true" />
                <span>Assistente</span>
              </button>
            </li>
          )}
          {lista.filter((m) => m.id === "config").map(botaoDoModulo)}
        </ul>
      </Secao>}
      {extra}
    </>
  );
}

export function CorpoDoModulo({ modulo, ir, caminho, search }: { modulo: Modulo; ir: Ir; caminho: string; search: Record<string, unknown> }) {
  const can = useCan();
  const atual = itemAtivo(modulos, caminho, search)?.item;
  const { travaDe } = useServicos();
  return (
    <nav className="cs-modulo" aria-label={modulo.label}>
      {gruposVisiveis(can, modulo).map((g, i) => {
        const linhas = (
          <ul className="cel-cartao cel-lista">
            {g.itens.map((s) => {
              const trava = travaDe(s); // SAAS-03: fora do plano, a linha abre a página do serviço
              return (
                <LinhaDeTela key={s.label + s.to} rotulo={s.label} nome={s.nome} to={trava ? `/servicos/${trava}` : s.to} search={trava ? { tela: destinoDoItem(s) } : s.search}
                  ir={ir} situacao={s.emBreve ? "Em breve" : undefined} atual={s === atual} travado={!!trava} />
              );
            })}
          </ul>
        );
        return g.titulo ? (
          <Secao key={g.titulo} titulo={g.titulo}>
            {linhas}
          </Secao>
        ) : (
          <div key={i}>{linhas}</div>
        );
      })}
    </nav>
  );
}
