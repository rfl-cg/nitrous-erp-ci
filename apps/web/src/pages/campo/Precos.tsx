import "../precos/precos.css";
import { useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useParams } from "@tanstack/react-router";
import { MagnifyingGlass } from "@phosphor-icons/react";
import { useState } from "react";
import { ehErroDeRede } from "../../lib/offline/rede";
import { api, useCan } from "../../lib/session";
import { Empty, Spinner, Tabs } from "../../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { LinkLinha } from "../../ui/LinkLinha";
import { FotoProduto } from "../../ui/FotoProduto";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { EnviarEncarte } from "../precos/EnviarEncarte";
import { RankingItem } from "../precos/RankingItem";
import { brlCentavos, difPct } from "../precos/util";
import { ComMicrofone } from "../../ui/Microfone";

type Aba = "enviar" | "consultar";

/** Modo vendedor › Mais › Preços dos concorrentes (LX-09): enviar o encarte (foto, PDF, print ou texto) e consultar o ranking de um produto. */
export function CampoPrecos() {
  const can = useCan();
  const nav = useNavigate();
  const podeEnviar = can("precos.concorrentes.criar");
  const [aba, setAba] = useState<Aba>(podeEnviar ? "enviar" : "consultar");
  const [busca, setBusca] = useState("");
  const precos = useQuery({
    queryKey: ["precos", "itens", busca, false, "campo"],
    enabled: aba === "consultar",
    queryFn: () => api.call(api.client.GET("/precos-concorrentes/itens", { params: { query: { busca: busca || undefined, per_page: 50 } } })),
  });
  // sem sinal os preços já consultados seguem na tela (o cache da consulta); erro com «Tentar de novo» só sem nada guardado (TD-ERRO-LISTAS-e)
  const { data, isPending } = precos;
  return (
    <div className="cp-pg pc" data-testid="campo-precos">
      {podeEnviar && <Tabs items={[{ value: "enviar" as Aba, label: "Enviar encarte" }, { value: "consultar" as Aba, label: "Consultar produto" }]} value={aba} onChange={setAba} />}
      {aba === "enviar" ? (
        <EnviarEncarte onConcluido={() => setAba("consultar")} />
      ) : (
        <>
          <label className="cp-busca"><MagnifyingGlass className="ic" /><ComMicrofone aoTexto={setBusca}><input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar produto" aria-label="Buscar produto" /></ComMicrofone></label>
          {!ehErroDeRede(precos.error) && <AvisoAtualizar q={precos} />}
          {isPending ? <div className="cp-centro"><Spinner /></div> : estadoDaLista(precos, false) === "erro" ? <ErroCarregar q={precos} oque="os preços dos concorrentes" /> : !data || data.items.length === 0 ? (
            <Empty title="Nenhum preço de concorrente" text="Envie um encarte e vincule os produtos aos do cadastro." />
          ) : (
            <ul className="pc-rank" style={{ gap: 8 }}>
              {data.items.map((i) => (
                <li key={i.item_id} style={{ gridTemplateColumns: "40px minmax(0, 1fr) auto", cursor: "pointer" }} {...linhaClicavel(() => void nav({ to: "/campo/precos/$itemId", params: { itemId: i.item_id } }), { href: `/campo/precos/${i.item_id}` })}>
                  <FotoProduto id={i.foto_id} w={96} className="cp-foto-mini pc-foto" />
                  <b><LinkLinha href={`/campo/precos/${i.item_id}`}>{i.item}</LinkLinha></b>
                  <span className="v num" style={{ gridColumn: 3, gridRow: "1 / span 2" }}>{brlCentavos(i.menor_centavos)}</span>
                  <small style={{ gridColumn: 2 }}>{i.onde} · nós {brlCentavos(i.nosso_preco_centavos)} <span className={`pc-dif num ${(i.diferenca_bp ?? 0) > 0 ? "mais" : "menos"}`}>{difPct(i.diferenca_bp)}</span></small>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  );
}

/** O ranking de um produto (top-3 dos concorrentes e os últimos preços), no Modo vendedor. */
export function CampoPrecoItem() {
  const { itemId } = useParams({ strict: false }) as { itemId: string };
  return (
    <div className="cp-pg pc">
      <Link to="/campo/precos" className="cp-lab-r">‹ Preços dos concorrentes</Link>
      <RankingItem itemId={itemId} />
    </div>
  );
}
