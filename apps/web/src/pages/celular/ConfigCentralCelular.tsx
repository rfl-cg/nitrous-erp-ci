// CEL-17A: o índice de Configurações no celular (desenho `config`): busca e grupos curtos; cada grupo abre a sua lista.
// Os dados, a permissão e a busca são os da central do computador (`useCentralDeConfiguracoes`).
import { Buildings, ChatCircleText, GearSix, HandCoins, Plugs, Storefront, UsersThree, type Icon } from "@phosphor-icons/react";
import { useNavigate, useRouterState } from "@tanstack/react-router";
import { useVoltarOu } from "../../lib/voltar";
import { Linha } from "../../ui/celular/Linha";
import { BuscaCelular } from "../../ui/celular/ListaCelular";
import { Tela } from "../../ui/celular/Tela";
import { Topo } from "../../ui/celular/Topo";
import { Microfone } from "../../ui/Microfone";
import { Empty, Spinner } from "../../ui/ui";
import { useCentralDeConfiguracoes } from "../configCentralDados";
import { GRUPOS_CONFIG, grupoDaRota, OPCOES_SO_DO_CELULAR } from "../configGrupos";
import type { ConfigOpcao } from "../configIndice";
import "./config-celular.css";

const ICONES: Record<string, Icon> = { empresa: Buildings, usuarios: UsersThree, financeiro: HandCoins, mensagens: ChatCircleText, integracoes: Plugs, sistema: GearSix, modulos: Storefront };

export default function ConfigCentralCelular() {
  const { me, busca, setBusca, opcoes } = useCentralDeConfiguracoes(OPCOES_SO_DO_CELULAR);
  const nav = useNavigate();
  const grupoId = useRouterState({ select: (s) => (s.location.search as { grupo?: string }).grupo });
  const grupo = GRUPOS_CONFIG.find((g) => g.id === grupoId);
  const buscando = busca.trim() !== "";
  const voltar = useVoltarOu(grupo ? "/configuracoes" : "/");

  if (me.isPending) return <Spinner />;
  if (me.isError) return <Empty title="Não foi possível carregar as configurações" text="Recarregue a página para tentar novamente." />;

  const abrir = (o: ConfigOpcao) => {
    const [to, q] = o.to.split("?");
    void nav({ to, search: Object.fromEntries(new URLSearchParams(q ?? "")) as never });
  };
  const linhaDaOpcao = (o: ConfigOpcao) => <Linha key={o.to} titulo={o.titulo} secundaria={o.descricao} seta href={o.to} aoTocar={() => abrir(o)} />;
  const visiveis = buscando ? opcoes : grupo ? opcoes.filter((o) => grupoDaRota(o.to).id === grupo.id) : [];

  return (
    <div className="config-central cfg-cel">
      <Tela
        nome={`config:${grupo?.id ?? "indice"}`}
        topo={<Topo titulo={grupo?.titulo ?? "Configurações"} aoVoltar={voltar} />}
      >
        <BuscaCelular rotulo="Buscar configuração" valor={busca} aoMudar={setBusca} ditado={<Microfone aoTexto={setBusca} />} />
        {buscando || grupo ? (
          <>
            <p role="status" className="sr-only">{visiveis.length === 1 ? "1 opção encontrada" : `${visiveis.length} opções encontradas`}</p>
            {visiveis.length ? <ul className="cel-cartao cfg-cel-lista">{visiveis.map(linhaDaOpcao)}</ul> : <Empty title="Nenhuma configuração encontrada" text="Tente outro termo. Aparecem apenas as opções disponíveis para o seu acesso." />}
          </>
        ) : (
          <ul className="cel-cartao cfg-cel-lista">
            {GRUPOS_CONFIG.filter((g) => opcoes.some((o) => grupoDaRota(o.to).id === g.id)).map((g) => {
              const Icone = ICONES[g.id];
              return <Linha key={g.id} titulo={g.titulo} secundaria={g.descricao} inicio={<Icone className="cfg-cel-ic" aria-hidden="true" />} seta href={`/configuracoes?grupo=${g.id}`} aoTocar={() => void nav({ to: "/configuracoes", search: { grupo: g.id } as never })} />;
            })}
          </ul>
        )}
      </Tela>
    </div>
  );
}
