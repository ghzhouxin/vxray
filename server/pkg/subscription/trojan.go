package subscription

import "v2ray-server/pkg/types"

func parseTrojan(nodeURL string) (*types.ParsedNode, error) {
	p, err := parseStandardURL(nodeURL, "trojan", "password")
	if err != nil {
		return nil, err
	}
	return newParsedNode(
		p.name,
		types.ProtocolTrojan,
		p.host,
		p.port,
		types.Map{"password": p.cred},
		buildTransport(p.query, types.SecurityTLS),
	), nil
}
