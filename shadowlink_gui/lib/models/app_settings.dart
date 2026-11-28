import '../config/app_config.dart';

/// User-chosen node configuration, persisted between launches.
class AppSettings {
  const AppSettings({
    this.isEntry = true,
    this.isRelay = false,
    this.isExit = false,
    this.socksPort = kDefaultSOCKSPort,
    this.systemProxy = true,
    this.deviceVpn = true,
  });

  /// Use this device as a client: run the local proxy and route through circuits.
  final bool isEntry;

  /// Forward encrypted traffic for other peers without seeing its contents.
  final bool isRelay;

  /// Carry other peers' traffic out to the internet from this IP address.
  final bool isExit;

  /// Port of the local SOCKS5/HTTP proxy on 127.0.0.1.
  final int socksPort;

  /// Point the operating system's proxy setting at the local proxy while connected.
  final bool systemProxy;

  /// Android: route every app through a device-wide VPN instead of only apps
  /// pointed at the local proxy.
  final bool deviceVpn;

  bool get hasAnyRole => isEntry || isRelay || isExit;

  AppSettings copyWith({
    bool? isEntry,
    bool? isRelay,
    bool? isExit,
    int? socksPort,
    bool? systemProxy,
    bool? deviceVpn,
  }) {
    return AppSettings(
      isEntry: isEntry ?? this.isEntry,
      isRelay: isRelay ?? this.isRelay,
      isExit: isExit ?? this.isExit,
      socksPort: socksPort ?? this.socksPort,
      systemProxy: systemProxy ?? this.systemProxy,
      deviceVpn: deviceVpn ?? this.deviceVpn,
    );
  }

  Map<String, dynamic> toJson() => {
        'entry': isEntry,
        'relay': isRelay,
        'exit': isExit,
        'socks_port': socksPort,
        'system_proxy': systemProxy,
        'device_vpn': deviceVpn,
      };

  factory AppSettings.fromJson(Map<String, dynamic> json) {
    final port = (json['socks_port'] as num?)?.toInt() ?? kDefaultSOCKSPort;
    final s = AppSettings(
      isEntry: json['entry'] as bool? ?? true,
      isRelay: json['relay'] as bool? ?? false,
      isExit: json['exit'] as bool? ?? false,
      socksPort: isValidPort(port) ? port : kDefaultSOCKSPort,
      systemProxy: json['system_proxy'] as bool? ?? true,
      deviceVpn: json['device_vpn'] as bool? ?? true,
    );
    return s.hasAnyRole ? s : s.copyWith(isEntry: true);
  }

  /// Ports below 1024 need administrator rights on most systems.
  static bool isValidPort(int port) => port >= 1024 && port <= 65535;

  @override
  bool operator ==(Object other) =>
      other is AppSettings &&
      other.isEntry == isEntry &&
      other.isRelay == isRelay &&
      other.isExit == isExit &&
      other.socksPort == socksPort &&
      other.systemProxy == systemProxy &&
      other.deviceVpn == deviceVpn;

  @override
  int get hashCode =>
      Object.hash(isEntry, isRelay, isExit, socksPort, systemProxy, deviceVpn);
}
