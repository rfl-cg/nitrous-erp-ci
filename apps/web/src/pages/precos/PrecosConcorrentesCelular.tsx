// CEL-09B: preços dos concorrentes no celular. Consultas, vínculo, ranking e envios são os do computador.
import { Gauge, UploadSimple } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import { useCan } from "../../lib/session";
import { BuscaCelular } from "../../ui/celular/ListaCelular";
import { Pilulas } from "../../ui/celular/Pilulas";
import { juntar, LinhaProduto } from "../../ui/LinhaProduto";
import { Button } from "../../ui/ui";
import TelaItensCel from "../itens/celular/TelaItensCel";
import { AbaEnvios, AvisosDosPrecos, FolhasDosPrecos, useConcorrentes, VaziosDosPrecos, type Aba } from "./PrecosConcorrentes";
import { brlCentavos, diaMes, difPct } from "./util";

type Filtro = "todos" | "maiores" | "sem";

function Produtos() {
  const can = useCan();
  const st = useConcorrentes();
  const { busca, setBusca, maisCaros, setMaisCaros, sem, setSem, setAberto, setLigando, cmp, semLig } = st;
  const filtro: Filtro = sem ? "sem" : maisCaros ? "maiores" : "todos";
  return (
    <>
      <BuscaCelular rotulo="Buscar produto" valor={busca} aoMudar={setBusca} testid="precos-busca" />
      <Pilulas<Filtro>
        rotulo="Filtrar preços"
        valor={filtro}
        aoEscolher={(v) => {
          setSem(v === "sem");
          setMaisCaros(v === "maiores");
        }}
        opcoes={[
          { valor: "todos", rotulo: "Todos os produtos" },
          { valor: "maiores", rotulo: "Apenas onde nosso preço é maior" },
          { valor: "sem", rotulo: "Sem produto vinculado", testid: "precos-sem-ligacao" },
        ]}
      />
      {!sem && cmp.data && <p className="pr-resumo">{cmp.data.empresas} concorrentes · {cmp.data.precos_mes} preços neste mês</p>}
      <AvisosDosPrecos st={st} />
      <VaziosDosPrecos st={st} />
      {!sem && !!cmp.data?.items.length && (
        <ul className="pr-lista" aria-label="Preços dos concorrentes" data-testid="precos-tabela">
          {cmp.data.items.map((i) => (
            <LinhaProduto
              key={i.item_id}
              foto={i.foto_id}
              nome={i.item}
              secundaria={juntar(i.onde, i.quando && diaMes(i.quando), i.vencido && "vencido")}
              toque={{ onClick: () => setAberto({ id: i.item_id, nome: i.item }) }}
              colunas={[
                { titulo: "Nosso preço", valor: brlCentavos(i.nosso_preco_centavos) },
                { titulo: "Menor preço concorrente", valor: brlCentavos(i.menor_centavos) },
                { titulo: "Diferença", valor: difPct(i.diferenca_bp), tom: (i.diferenca_bp ?? 0) > 0 ? "perigo" : (i.diferenca_bp ?? 0) < 0 ? "ok" : undefined },
              ]}
            />
          ))}
        </ul>
      )}
      {sem && !!semLig.data?.items.length && (
        <ul className="pr-lista" aria-label="Sem produto vinculado">
          {semLig.data.items.map((p) => (
            <LinhaProduto key={p.id} nome={p.nome} secundaria={juntar(p.empresa, diaMes(p.observado_em))} colunas={[{ titulo: "Último preço", valor: brlCentavos(p.preco_centavos) }]}>
              {can("precos.concorrentes.editar") && (
                <button type="button" className="btn pr-vincular" onClick={() => setLigando(p.id)}>Vincular a um produto…</button>
              )}
            </LinhaProduto>
          ))}
        </ul>
      )}
      <FolhasDosPrecos st={st} />
    </>
  );
}

export default function PrecosConcorrentesCelular({ aba, abas, aoTeto, aoEnviar }: { aba: Aba; abas: ReactNode; aoTeto: () => void; aoEnviar: () => void }) {
  const can = useCan();
  return (
    <TelaItensCel
      nome="precos-concorrentes"
      titulo="Preços dos concorrentes"
      abas={abas}
      acoes={can("precos.concorrentes.config") ? [{ rotulo: "Teto de IA", icone: Gauge, abre: "dialog", aoTocar: aoTeto }] : []}
    >
      {can("precos.concorrentes.criar") && (
        <Button type="button" className="primary cel-bt largo" data-testid="precos-enviar" onClick={aoEnviar}>
          <UploadSimple aria-hidden="true" className="ic" />
          Enviar encarte
        </Button>
      )}
      {aba === "produtos" ? <Produtos /> : <AbaEnvios podeExcluir={can("precos.concorrentes.excluir")} />}
    </TelaItensCel>
  );
}
