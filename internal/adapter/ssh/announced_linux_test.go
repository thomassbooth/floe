package ssh

const announcedLine = "=;eth0;IPv4;Den;_ssh._tcp;local;den.local;172.18.0.3;22;\n"

// announcedOutput is what avahi-browse 0.8 says.
const announcedOutput = `+;eth0;IPv4;Den\032b\059\032x;SSH Remote Terminal;local
+;eth0;IPv6;Den\032b\059\032x;SSH Remote Terminal;local
=;eth0;IPv4;Den\032b\059\032x;SSH Remote Terminal;local;den.local;172.18.0.3;22;
=;eth0;IPv6;Den\032b\059\032x;SSH Remote Terminal;local;den.local;fe80::1;22;
+;eth0;IPv4;attic;SSH Remote Terminal;local
=;eth0;IPv4;attic;SSH Remote Terminal;local;attic.local;172.18.0.4;2222;"a;b"
-;eth0;IPv4;attic;SSH Remote Terminal;local
`
