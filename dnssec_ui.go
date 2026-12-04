package main

import (
	"fmt"
	"strings"

	"netscope/internal/probe"
)

func (a *workspace) dnssecText(v probe.DNSSECEvidence) string {
	base := fmt.Sprintf("%s · AD=%t · DO=%t · RRSIG=%d · NSEC/NSEC3=%d",
		a.tr("DNSSEC evidence"), v.AD, v.DO, v.Signatures, v.DenialRecords)
	state := map[string]string{"Secure": "Secure", "Bogus": "Bogus", "Indeterminate": "Indeterminate"}[v.Validation.State]
	if state == "" {
		return base + " · " + a.tr("independent validation not run")
	}
	translated := map[string]string{"Secure": a.tr("DNSSEC Secure"), "Bogus": a.tr("DNSSEC Bogus"), "Indeterminate": a.tr("DNSSEC Indeterminate")}[state]
	parts := []string{base, a.tr("local validation") + ": " + translated}
	if v.Validation.Anchor != "" {
		parts = append(parts, a.tr("Trust anchor")+": "+v.Validation.Anchor)
	}
	if v.Validation.Zone != "" {
		parts = append(parts, a.tr("Validated zone")+": "+v.Validation.Zone)
	}
	if v.Validation.VerifiedRRsets > 0 {
		parts = append(parts, fmt.Sprintf("%d "+a.tr("RRsets verified"), v.Validation.VerifiedRRsets))
	}
	if v.Validation.Reason != "" {
		reasons := map[string]string{
			"queried answer RRset, CNAME chain, and DNSKEY/DS chain verified locally":                  "查询应答 RRset、CNAME 链及 DNSKEY/DS 信任链均已本地验证",
			"negative responses require independently validated NSEC/NSEC3 proofs":                     "负向应答需要独立验证 NSEC/NSEC3 证明，当前尚未实现",
			"delegation has no DS RRset; authenticated denial proof is not implemented":                "委派未返回 DS RRset，尚未实现经认证的无 DS 证明",
			"delegation uses an unsupported DS digest algorithm":                                       "委派使用了当前不支持的 DS 摘要算法",
			"root DNSKEY RRset does not match a current IANA trust anchor or its signature is invalid": "根 DNSKEY RRset 与当前 IANA 信任锚不匹配，或签名无效",
			"DNSSEC query budget exceeded":                                                             "DNSSEC 查询预算已耗尽",
			"NXDOMAIN requires independently validated NSEC/NSEC3 denial proofs; not validated":        "NXDOMAIN 需要独立验证 NSEC/NSEC3 否定证明，目前未验证",
			"resolver returned SERVFAIL; no authenticated DNSSEC conclusion can be drawn":              "解析器返回 SERVFAIL，无法得出经过认证的 DNSSEC 结论",
			"DNS response was not suitable for independent positive-answer validation":                 "DNS 响应不适用于独立正向应答验证",
			"missing RRSIG for authenticated RRset":                                                    "已认证区域的 RRset 缺少 RRSIG 签名",
			"RRSIG signer is not an ancestor of the RRset owner":                                       "RRSIG 签名者不是 RRset 所有者的祖先区域",
			"no current root trust anchor is configured":                                               "未配置当前有效的根信任锚",
			"DNSSEC signing algorithm is unsupported by this build":                                    "当前版本不支持该 DNSSEC 签名算法",
		}
		reason := v.Validation.Reason
		if translated, ok := reasons[reason]; ok {
			reason = translated
		}
		parts = append(parts, a.tr("Validation detail")+": "+reason)
	}
	return strings.Join(parts, " · ")
}
