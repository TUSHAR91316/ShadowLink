/// Live counters reported by the ShadowLink engine.
///
/// Desktop daemons print these as `SLSTAT {json}` lines in `--gui` mode; the
/// mobile engine returns the same JSON from `MobileNode.StatsJSON()`.
class NodeStats {
  const NodeStats({
    this.phase = '',
    this.peerId = '',
    this.listenAddrs = const [],
    this.peers = 0,
    this.socksPort = 0,
    this.bytesUp = 0,
    this.bytesDown = 0,
    this.circuitsOk = 0,
    this.circuitsFailed = 0,
    this.activeCircuits = 0,
    this.served = 0,
    this.activeServed = 0,
    this.lastError = '',
    this.lastErrorAge = 0,
    this.uptime = 0,
    this.rateUp = 0,
    this.rateDown = 0,
    this.vpn = false,
    this.direct = false,
    this.noRelay = false,
    this.proxySet = false,
  });

  static const empty = NodeStats();

  final String phase;
  final String peerId;
  final List<String> listenAddrs;
  final int peers;
  final int socksPort;
  final int bytesUp;
  final int bytesDown;
  final int circuitsOk;
  final int circuitsFailed;
  final int activeCircuits;
  final int served;
  final int activeServed;
  final String lastError;
  final int lastErrorAge;
  final int uptime;

  /// Android: a device-wide VPN is routing every app.
  final bool vpn;

  /// Desktop entry+exit: no other exit is online, so this device's own
  /// traffic leaves directly from its IP instead of through circuits.
  final bool direct;

  /// No relay is online, so circuits go straight to the exit, which then sees
  /// both this device's IP and the site.
  final bool noRelay;

  /// Desktop: the OS system proxy really points at this node now.
  final bool proxySet;

  /// Bytes per second, computed by the app from consecutive samples.
  final double rateUp;
  final double rateDown;

  bool get isReady => phase == 'ready';

  factory NodeStats.fromJson(Map<String, dynamic> json) {
    int asInt(String k) => (json[k] as num?)?.toInt() ?? 0;
    return NodeStats(
      phase: json['phase'] as String? ?? '',
      peerId: json['peer_id'] as String? ?? '',
      listenAddrs: (json['listen_addrs'] as List?)?.cast<String>() ?? const [],
      peers: asInt('peers'),
      socksPort: asInt('socks_port'),
      bytesUp: asInt('bytes_up'),
      bytesDown: asInt('bytes_down'),
      circuitsOk: asInt('circuits_ok'),
      circuitsFailed: asInt('circuits_failed'),
      activeCircuits: asInt('active_circuits'),
      served: asInt('served'),
      activeServed: asInt('active_served'),
      lastError: json['last_error'] as String? ?? '',
      lastErrorAge: asInt('last_error_age_s'),
      uptime: asInt('uptime_s'),
      vpn: json['vpn'] as bool? ?? false,
      direct: json['direct'] as bool? ?? false,
      noRelay: json['no_relay'] as bool? ?? false,
      proxySet: json['proxy_set'] as bool? ?? false,
    );
  }

  /// Returns a copy with transfer rates derived from [previous], sampled
  /// [elapsedSeconds] earlier.
  NodeStats withRatesFrom(NodeStats previous, double elapsedSeconds) {
    if (elapsedSeconds <= 0) return this;
    double rate(int now, int before) =>
        now >= before ? (now - before) / elapsedSeconds : 0;
    return NodeStats(
      phase: phase,
      peerId: peerId,
      listenAddrs: listenAddrs,
      peers: peers,
      socksPort: socksPort,
      bytesUp: bytesUp,
      bytesDown: bytesDown,
      circuitsOk: circuitsOk,
      circuitsFailed: circuitsFailed,
      activeCircuits: activeCircuits,
      served: served,
      activeServed: activeServed,
      lastError: lastError,
      lastErrorAge: lastErrorAge,
      uptime: uptime,
      rateUp: rate(bytesUp, previous.bytesUp),
      rateDown: rate(bytesDown, previous.bytesDown),
      vpn: vpn,
      direct: direct,
      noRelay: noRelay,
      proxySet: proxySet,
    );
  }

  /// Public addresses first, then LAN, with loopback and link-local dropped.
  List<String> get usefulAddrs {
    bool hidden(String a) =>
        a.startsWith('/ip4/127.') ||
        a.startsWith('/ip4/169.254.') ||
        a.startsWith('/ip6/::1') ||
        a.startsWith('/ip6/fe80');
    return listenAddrs.where((a) => !hidden(a)).toList();
  }
}

/// Formats a byte count as a short human-readable string (e.g. "4.2 MB").
String formatBytes(num bytes) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  var value = bytes.toDouble();
  var unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  final digits = unit == 0 || value >= 100 ? 0 : 1;
  return '${value.toStringAsFixed(digits)} ${units[unit]}';
}

/// Formats a rate in bytes per second (e.g. "1.3 MB/s").
String formatRate(double bytesPerSecond) => '${formatBytes(bytesPerSecond)}/s';

/// Formats seconds as H:MM:SS, or M:SS under an hour.
String formatDuration(int totalSeconds) {
  final h = totalSeconds ~/ 3600;
  final m = (totalSeconds % 3600) ~/ 60;
  final s = totalSeconds % 60;
  final mm = m.toString().padLeft(2, '0');
  final ss = s.toString().padLeft(2, '0');
  return h > 0 ? '$h:$mm:$ss' : '$m:$ss';
}

/// Shortens a libp2p peer ID for display: "12D3Ko…TswXiL".
String shortPeerId(String id) => id.length <= 16
    ? id
    : '${id.substring(0, 6)}…${id.substring(id.length - 6)}';
