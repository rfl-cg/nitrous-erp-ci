import { GearSix } from "@phosphor-icons/react";
import { Link, useRouter } from "@tanstack/react-router";
import { useState } from "react";
import { useCan, useMe } from "../lib/session";
import { Empty, Field, Input, Spinner } from "../ui/ui";
import { configIndice, normalizarConfig } from "./configIndice";
import "./config-central.css";
import { ComMicrofone } from "../ui/Microfone";

export function ConfigCentral() {
  const can = useCan();
  const me = useMe();
  const router = useRouter();
  const [busca, setBusca] = useState("");
  const termos = normalizarConfig(busca).split(/\s+/).filter(Boolean);
  const rotas = new Set(Object.values(router.routesById).map((rota) => rota.fullPath));
  const opcoes = configIndice.filter((opcao) => rotas.has(opcao.to.split("?")[0]) && (!opcao.perm || can(opcao.perm)) && termos.every((termo) => normalizarConfig(`${opcao.titulo} ${opcao.descricao} ${opcao.palavras}`).includes(termo)));
  if (me.isPending) return <Spinner />;
  if (me.isError) return <Empty title="Não foi possível carregar as configurações" text="Recarregue a página para tentar novamente." />;
  return <div className="config-central">
    <div className="page-head"><div><h1>Configurações</h1><p>Encontre as configurações da empresa e dos módulos.</p></div></div>
    <Field como="div" className="config-busca" label="Buscar configuração"><ComMicrofone aoTexto={setBusca}><Input type="search" aria-label="Buscar configuração" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Ex.: certificado, CSC, senha" /></ComMicrofone></Field>
    <p role="status" className="muted">{opcoes.length} opções encontradas</p>
    {[...new Set(opcoes.map((o) => o.secao))].map((secao) => <section key={secao} aria-label={secao}><h2>{secao}</h2><div className="config-grade">{opcoes.filter((o) => o.secao === secao).map((o) => <Link className="config-cartao" key={o.to} to={o.to.split("?")[0]} search={Object.fromEntries(new URLSearchParams(o.to.split("?")[1] ?? "")) as never}><GearSix size={24} aria-hidden="true" /><div><strong>{o.titulo}</strong><p>{o.descricao}</p></div></Link>)}</div></section>)}
    {!opcoes.length && <Empty title="Nenhuma configuração encontrada" text="Tente outro termo. Aparecem apenas as opções disponíveis para o seu acesso." />}
  </div>;
}
