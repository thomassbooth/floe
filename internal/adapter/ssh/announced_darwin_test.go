package ssh

const announcedLine = "Den._ssh._tcp  SRV  0 0 22 den.local. ; Replace with unicast FQDN of target host\n"

// announcedOutput is what dns-sd of macOS 26 says.
const announcedOutput = `Browsing for _ssh._tcp.local
DATE: ---Thu 24 Dec 2026---
21:37:08.463  ...STARTING...

; To direct clients to browse a different domain, substitute that domain in place of '@'
lb._dns-sd._udp                                 PTR     @

; In the list of services below, the SRV records will typically reference dot-local Multicast DNS names.

_ssh._tcp                                       PTR     Den\032Mac;\032(old)\.x._ssh._tcp
Den\032Mac;\032(old)\.x._ssh._tcp               SRV     0 0 22 den.local. ; Replace with unicast FQDN of target host
Den\032Mac;\032(old)\.x._ssh._tcp               TXT     ""

_ssh._tcp                                       PTR     attic._ssh._tcp
attic._ssh._tcp                                 SRV     0 0 2222 attic.local. ; Replace with unicast FQDN of target host
attic._ssh._tcp                                 TXT     ""
`
