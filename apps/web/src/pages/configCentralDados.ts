// CEL-17A: o que a central de configurações mostra, para o computador e o celular (mesma busca, permissão e rotas).
import { useRouter } from "@tanstack/react-router";
import { useEstadoDaTela } from "../lib/estado-da-tela";
import { useCan, useMe } from "../lib/session";
import { configIndice, normalizarConfig, type ConfigOpcao } from "./configIndice";

export function useCentralDeConfiguracoes(extras: ConfigOpcao[] = []) {
  const can = useCan();
  const me = useMe();
  const router = useRouter();
  const [busca, setBusca] = useEstadoDaTela("config:busca", "");
  const termos = normalizarConfig(busca).split(/\s+/).filter(Boolean);
  const rotas = new Set(Object.values(router.routesById).map((rota) => rota.fullPath));
  // os extras são rotas conhecidas, inclusive as de parâmetro («/relatorios/logs» é `/relatorios/$grupo`)
  const opcoes = [...configIndice.filter((opcao) => rotas.has(opcao.to.split("?")[0])), ...extras].filter((opcao) => (!opcao.perm || can(opcao.perm)) && termos.every((termo) => normalizarConfig(`${opcao.titulo} ${opcao.descricao} ${opcao.palavras}`).includes(termo)));
  return { me, busca, setBusca, opcoes };
}
