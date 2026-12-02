export namespace config {
	
	export class N2N6EdgeConfig {
	    server: string;
	    backup_server: string;
	    community: string;
	    key: string;
	    cipher: string;
	    ip_mode: string;
	    static_ip: string;
	    skip_ip_check: boolean;
	    gaming_mode: boolean;
	    ws_mode: boolean;
	    relay_stance: number;
	    server_token: string;
	    ip_stack: string;
	    multicast: boolean;
	    packet_fwd: boolean;
	    custom_route: string;
	    adapter_name: string;
	    local_port: number;
	    mgmt_port: number;
	    extra_args: string;
	
	    static createFrom(source: any = {}) {
	        return new N2N6EdgeConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.backup_server = source["backup_server"];
	        this.community = source["community"];
	        this.key = source["key"];
	        this.cipher = source["cipher"];
	        this.ip_mode = source["ip_mode"];
	        this.static_ip = source["static_ip"];
	        this.skip_ip_check = source["skip_ip_check"];
	        this.gaming_mode = source["gaming_mode"];
	        this.ws_mode = source["ws_mode"];
	        this.relay_stance = source["relay_stance"];
	        this.server_token = source["server_token"];
	        this.ip_stack = source["ip_stack"];
	        this.multicast = source["multicast"];
	        this.packet_fwd = source["packet_fwd"];
	        this.custom_route = source["custom_route"];
	        this.adapter_name = source["adapter_name"];
	        this.local_port = source["local_port"];
	        this.mgmt_port = source["mgmt_port"];
	        this.extra_args = source["extra_args"];
	    }
	}
	export class V3EdgeConfig {
	    server: string;
	    community: string;
	    key: string;
	    cipher: string;
	    ip_mode: string;
	    static_ip: string;
	    skip_ip_check: boolean;
	    nickname: string;
	    multicast: boolean;
	    force_relay: boolean;
	    packet_fwd: boolean;
	    header_enc: boolean;
	    compress: string;
	    adapter_name: string;
	    mtu: number;
	    local_port: number;
	    mgmt_port: number;
	    extra_args: string;
	
	    static createFrom(source: any = {}) {
	        return new V3EdgeConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.community = source["community"];
	        this.key = source["key"];
	        this.cipher = source["cipher"];
	        this.ip_mode = source["ip_mode"];
	        this.static_ip = source["static_ip"];
	        this.skip_ip_check = source["skip_ip_check"];
	        this.nickname = source["nickname"];
	        this.multicast = source["multicast"];
	        this.force_relay = source["force_relay"];
	        this.packet_fwd = source["packet_fwd"];
	        this.header_enc = source["header_enc"];
	        this.compress = source["compress"];
	        this.adapter_name = source["adapter_name"];
	        this.mtu = source["mtu"];
	        this.local_port = source["local_port"];
	        this.mgmt_port = source["mgmt_port"];
	        this.extra_args = source["extra_args"];
	    }
	}
	export class ServerBookmark {
	    host: string;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new ServerBookmark(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.note = source["note"];
	    }
	}
	export class Config {
	    active_core: string;
	    saved_servers: ServerBookmark[];
	    v3: V3EdgeConfig;
	    n2n6: N2N6EdgeConfig;
	    broadcast_enabled: boolean;
	    auto_metric_1: boolean;
	    close_action: string;
	    theme: string;
	    log_level: string;
	    log_max_size_mb: number;
	    log_max_backups: number;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.active_core = source["active_core"];
	        this.saved_servers = this.convertValues(source["saved_servers"], ServerBookmark);
	        this.v3 = this.convertValues(source["v3"], V3EdgeConfig);
	        this.n2n6 = this.convertValues(source["n2n6"], N2N6EdgeConfig);
	        this.broadcast_enabled = source["broadcast_enabled"];
	        this.auto_metric_1 = source["auto_metric_1"];
	        this.close_action = source["close_action"];
	        this.theme = source["theme"];
	        this.log_level = source["log_level"];
	        this.log_max_size_mb = source["log_max_size_mb"];
	        this.log_max_backups = source["log_max_backups"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	

}

export namespace edgemgmt {
	
	export class Peer {
	    ip4addr: string;
	    macaddr: string;
	    sockaddr: string;
	    nick: string;
	    mode: string;
	    is_p2p: boolean;
	    os: string;
	    version: string;
	    nat_type: string;
	    last_seen: number;
	
	    static createFrom(source: any = {}) {
	        return new Peer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip4addr = source["ip4addr"];
	        this.macaddr = source["macaddr"];
	        this.sockaddr = source["sockaddr"];
	        this.nick = source["nick"];
	        this.mode = source["mode"];
	        this.is_p2p = source["is_p2p"];
	        this.os = source["os"];
	        this.version = source["version"];
	        this.nat_type = source["nat_type"];
	        this.last_seen = source["last_seen"];
	    }
	}

}

export namespace logger {
	
	export class Entry {
	    id: number;
	    time: string;
	    level: string;
	    source: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.time = source["time"];
	        this.level = source["level"];
	        this.source = source["source"];
	        this.message = source["message"];
	    }
	}

}

export namespace main {
	
	export class AppInfo {
	    name: string;
	    version: string;
	    author: string;
	    github_url: string;
	    v3_version: string;
	    n2n6_version: string;
	    base_dir: string;
	
	    static createFrom(source: any = {}) {
	        return new AppInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.author = source["author"];
	        this.github_url = source["github_url"];
	        this.v3_version = source["v3_version"];
	        this.n2n6_version = source["n2n6_version"];
	        this.base_dir = source["base_dir"];
	    }
	}

}

export namespace manager {
	
	export class Status {
	    state: string;
	    core: string;
	    pid: number;
	    mgmt_port: number;
	    is_local_server: boolean;
	    virtual_ip: string;
	    server: string;
	    community: string;
	    version: string;
	    last_error: string;
	    broadcast: boolean;
	    started_at: number;
	    uptime_sec: number;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.core = source["core"];
	        this.pid = source["pid"];
	        this.mgmt_port = source["mgmt_port"];
	        this.is_local_server = source["is_local_server"];
	        this.virtual_ip = source["virtual_ip"];
	        this.server = source["server"];
	        this.community = source["community"];
	        this.version = source["version"];
	        this.last_error = source["last_error"];
	        this.broadcast = source["broadcast"];
	        this.started_at = source["started_at"];
	        this.uptime_sec = source["uptime_sec"];
	    }
	}

}

export namespace toolbox {
	
	export class AdapterInfo {
	    name: string;
	    description: string;
	    mac: string;
	    ipv4: string;
	    metric: number;
	    is_tap: boolean;
	    connected: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AdapterInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.mac = source["mac"];
	        this.ipv4 = source["ipv4"];
	        this.metric = source["metric"];
	        this.is_tap = source["is_tap"];
	        this.connected = source["connected"];
	    }
	}
	export class NATResult {
	    server: string;
	    nat_type: string;
	    public_addr: string;
	    local_addr: string;
	    p2p_rating: string;
	    advice: string;
	
	    static createFrom(source: any = {}) {
	        return new NATResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server = source["server"];
	        this.nat_type = source["nat_type"];
	        this.public_addr = source["public_addr"];
	        this.local_addr = source["local_addr"];
	        this.p2p_rating = source["p2p_rating"];
	        this.advice = source["advice"];
	    }
	}
	export class PingSnapshot {
	    target: string;
	    running: boolean;
	    history: number[];
	    lines: string[];
	    avg_ms: number;
	    min_ms: number;
	    loss_pct: number;
	    sent: number;
	    lost: number;
	
	    static createFrom(source: any = {}) {
	        return new PingSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.running = source["running"];
	        this.history = source["history"];
	        this.lines = source["lines"];
	        this.avg_ms = source["avg_ms"];
	        this.min_ms = source["min_ms"];
	        this.loss_pct = source["loss_pct"];
	        this.sent = source["sent"];
	        this.lost = source["lost"];
	    }
	}
	export class PortSpeedResult {
	    target: string;
	    port: number;
	    port_open: boolean;
	    port_rtt_ms: number;
	    port_detail: string;
	    speed_mbps: number;
	    speed_detail: string;
	
	    static createFrom(source: any = {}) {
	        return new PortSpeedResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.port = source["port"];
	        this.port_open = source["port_open"];
	        this.port_rtt_ms = source["port_rtt_ms"];
	        this.port_detail = source["port_detail"];
	        this.speed_mbps = source["speed_mbps"];
	        this.speed_detail = source["speed_detail"];
	    }
	}
	export class TAPStatus {
	    installed: boolean;
	    running: boolean;
	    adapter_name: string;
	    description: string;
	    guid: string;
	    mac: string;
	    ipv4: string;
	    metric: number;
	    driver_ver: string;
	    status_text: string;
	
	    static createFrom(source: any = {}) {
	        return new TAPStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.installed = source["installed"];
	        this.running = source["running"];
	        this.adapter_name = source["adapter_name"];
	        this.description = source["description"];
	        this.guid = source["guid"];
	        this.mac = source["mac"];
	        this.ipv4 = source["ipv4"];
	        this.metric = source["metric"];
	        this.driver_ver = source["driver_ver"];
	        this.status_text = source["status_text"];
	    }
	}

}

export namespace winutil {
	
	export class FirewallStatus {
	    allowed: boolean;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new FirewallStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.allowed = source["allowed"];
	        this.detail = source["detail"];
	    }
	}

}

