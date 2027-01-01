import { ArrowsLeftRight, Check, DownloadSimple, FileXls, Info, Sparkle, Swap } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { useCan } from "../../lib/session";
import { Button, Spinner } from "../../ui/ui";
import { DadosExemplo } from "./DadosExemplo";
import { Corpo, Rodape, Seta, useTelaSuja, type Ctx } from "./comum";
import "./telas-dia.css";

// ONB-02 · tela 6 «Trazer seus dados»: só compõe o que já existe (migração pela API do GestãoClick, os assistentes de
// importação por planilha e os dados de exemplo).
const MigrarPelaAPI = lazy(() => import("../migracao/MigrarPelaAPI").then((m) => ({ default: m.MigrarPelaAPI })));

type Origem = "gestaoclick" | "planilhas" | "outro" | "zero";

const ORIGENS: { id: Origem; nome: string; texto: string; icone: React.ReactNode }[] = [
  { id: "gestaoclick", nome: "Do GestãoClick", texto: "Com a chave da API: clientes, produtos, estoque e contas", icone: <ArrowsLeftRight className="ic" /> },
  { id: "planilhas", nome: "De planilhas", texto: "Excel ou CSV, com o modelo do Nitrous ou o seu", icone: <FileXls className="ic" /> },
  { id: "outro", nome: "De outro sistema", texto: "Exporte os dados; as colunas são associadas automaticamente", icone: <Swap className="ic" /> },
  { id: "zero", nome: "Começar do zero", texto: "Cadastre gradualmente", icone: <Sparkle className="ic" /> },
];

/** Os assistentes de importação que já existem; cada um aparece para quem pode usá-lo. */
const IMPORTAR = [
  { nome: "Clientes", para: "/cadastros/clientes/importar", perm: "cadastros.clientes.importar" },
  { nome: "Fornecedores", para: "/cadastros/fornecedores/importar", perm: "cadastros.fornecedores.importar" },
  { nome: "Produtos", para: "/itens/produtos/importar", perm: "itens.produtos.importar" },
  { nome: "Serviços", para: "/itens/servicos/importar", perm: "itens.servicos.importar" },
  { nome: "Contas a pagar", para: "/financeiro/contas-a-pagar/importar", perm: "financeiro.pagar.criar" },
  { nome: "Contas a receber", para: "/financeiro/contas-a-receber/importar", perm: "financeiro.receber.criar" },
] as const;

export function TelaDados({ ctx }: { ctx: Ctx }) {
  const can = useCan();
  const [origem, setOrigem] = useState<Origem | null>(null);
  const [tokens, setTokens] = useState(false); // tokens do GestãoClick colados e ainda não guardados
  useTelaSuja(ctx, tokens);
  const feito = ctx.status.passos.some((p) => p.id === "dados" && p.estado === "feito");
  const lista = IMPORTAR.filter((i) => can(i.perm));
  return (
    <section className="cfg-scr" data-s="dados">
      <Corpo icone={<ArrowsLeftRight className="ic" />} titulo="Importar seus dados" lead="Selecione a origem dos clientes, produtos e contas.">
        <div className="cfg-opts" role="group" aria-label="Origem dos dados">
          {ORIGENS.map((o) => (
            <button key={o.id} type="button" className="cfg-opt" aria-pressed={origem === o.id} onClick={() => setOrigem(o.id)} data-testid={`cfg-origem-${o.id}`}>
              <span className="oi">{o.icone}</span>
              <span className="ot"><b>{o.nome}</b><small>{o.texto}</small></span>
              <span className="ock"><Check className="ic" weight="bold" /></span>
            </button>
          ))}
        </div>

        {origem === "gestaoclick" && (
          <div className="cfg-bloco" data-testid="cfg-gc">
            {can("migracao.executar")
              ? <Suspense fallback={<Spinner />}><MigrarPelaAPI onSujo={setTokens} /></Suspense>
              : <p className="cfg-note"><Info className="ic" /><span>Solicite ao administrador: a migração do GestãoClick exige a permissão de migrar dados.</span></p>}
          </div>
        )}

        {(origem === "planilhas" || origem === "outro") && (
          <div className="cfg-bloco" data-testid="cfg-planilhas">
            <p className="cfg-hint">{origem === "outro" ? "Exporte em CSV ou Excel no sistema anterior. As colunas são associadas automaticamente e você confere antes de salvar." : "Baixe o modelo ou envie a sua planilha: as colunas são associadas e exibidas antes de salvar."} Depois, volte para este passo.</p>
            {lista.length === 0 ? <p className="cfg-note"><Info className="ic" /><span>Solicite ao administrador: o seu usuário não tem permissão para importar planilhas.</span></p> : (
              <ul className="cfg-stl">
                {lista.map((i) => (
                  <li key={i.para}>
                    <span className="stt"><b>{i.nome}</b></span>
                    <Link to={i.para as "/"} className="btn sm" aria-label={`Importar ${i.nome}`}><DownloadSimple className="ic" />Importar</Link>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        {origem === "zero" && (
          <div className="cfg-bloco" data-testid="cfg-zero">
            <p className="cfg-hint">Os cadastros são criados à medida que você vende.</p>
            {can("config.dados_exemplo|config.empresa") && <DadosExemplo />}
          </div>
        )}
      </Corpo>
      <Rodape ctx={ctx}>
        <span className="grow" />
        <Button type="button" className="primary xl" carregando={ctx.ocupado} disabled={!origem && !feito} onClick={() => void ctx.continuar(ctx.descartar)} data-testid="cfg-continuar">Continuar<Seta /></Button>
      </Rodape>
    </section>
  );
}
