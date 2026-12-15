package web

import (
	"strconv"
	"strings"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/config"
	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/i18n"
)

func splitSMBList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\r' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

func parseOptionalInt(v values, key string) (int, error) {
	raw := strings.TrimSpace(v.Get(key))
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, i18n.Errorf("%s invalide: %q", key, raw)
	}
	return n, nil
}

func parseSMBGlobal(v values, base config.SMB) (config.SMB, error) {
	s := base
	s.Enable = v.Bool("enable")
	s.Workgroup = strings.TrimSpace(v.Get("workgroup"))
	s.NetBIOSName = strings.TrimSpace(v.Get("netbios_name"))
	s.ServerString = strings.TrimSpace(v.Get("server_string"))
	s.LocalMaster = v.Bool("local_master")
	s.DomainMaster = v.Bool("domain_master")
	s.PreferredMaster = v.Bool("preferred_master")
	s.TimeServer = v.Bool("time_server")
	s.WINSSupport = v.Bool("wins_support")
	s.WINSServer = strings.TrimSpace(v.Get("wins_server"))
	s.Interfaces = splitSMBList(v.Get("interfaces"))
	s.BindInterfaces = v.Bool("bind_interfaces_only")
	s.MinProtocol = strings.TrimSpace(v.Get("min_protocol"))
	s.MaxProtocol = strings.TrimSpace(v.Get("max_protocol"))
	s.UnixCharset = strings.TrimSpace(v.Get("unix_charset"))
	s.DOSCharset = strings.TrimSpace(v.Get("dos_charset"))
	level, err := parseOptionalInt(v, "log_level")
	if err != nil {
		return s, err
	}
	s.LogLevel = level
	s.MapToGuest = strings.TrimSpace(v.Get("map_to_guest"))
	s.GuestAccount = strings.TrimSpace(v.Get("guest_account"))
	s.NullPasswords = v.Bool("null_passwords")
	if v.Has("unix_extensions") {
		enabled := v.Bool("unix_extensions")
		s.UnixExtensions = &enabled
	} else {
		s.UnixExtensions = nil
	}
	s.EASupport = v.Bool("ea_support")
	s.StoreDOSAttrs = v.Bool("store_dos_attributes")
	s.HostsAllow = strings.TrimSpace(v.Get("hosts_allow"))
	s.HostsDeny = strings.TrimSpace(v.Get("hosts_deny"))
	s.Extra = strings.TrimSpace(v.Get("extra"))
	return s, nil
}

func findSMBShare(c *config.Config, name string) (config.SMShare, error) {
	for _, s := range c.Services.SMB.Shares {
		if strings.EqualFold(s.Name, name) {
			return s, nil
		}
	}
	return config.SMShare{}, i18n.Errorf("partage inconnu: %s", name)
}

func parseSMBShare(v values, base config.SMShare) (config.SMShare, error) {
	s := base
	s.Name = strings.TrimSpace(v.Get("name"))
	if s.Name == "" {
		s.Name = base.Name
	}
	s.Path = strings.TrimSpace(v.Get("path"))
	if s.Path == "" {
		s.Path = base.Path
	}
	s.Comment = strings.TrimSpace(v.Get("comment"))
	s.Readonly = v.Bool("readonly")
	s.GuestOK = v.Bool("guest_ok")
	s.GuestOnly = v.Bool("guest_only")
	s.AccessBased = v.Bool("access_based_share_enum")
	s.ValidUsers = strings.TrimSpace(v.Get("valid_users"))
	s.InvalidUsers = strings.TrimSpace(v.Get("invalid_users"))
	s.ReadList = strings.TrimSpace(v.Get("read_list"))
	s.WriteList = strings.TrimSpace(v.Get("write_list"))
	s.AdminUsers = strings.TrimSpace(v.Get("admin_users"))
	s.HostsAllow = strings.TrimSpace(v.Get("hosts_allow"))
	s.HostsDeny = strings.TrimSpace(v.Get("hosts_deny"))
	maxConn, err := parseOptionalInt(v, "max_connections")
	if err != nil {
		return s, err
	}
	s.MaxConnections = maxConn
	s.ForceUser = strings.TrimSpace(v.Get("force_user"))
	s.ForceGroup = strings.TrimSpace(v.Get("force_group"))
	s.CreateMask = strings.TrimSpace(v.Get("create_mask"))
	s.DirectoryMask = strings.TrimSpace(v.Get("directory_mask"))
	s.InheritPermissions = v.Bool("inherit_permissions")
	s.InheritACLs = v.Bool("inherit_acls")
	s.InheritOwner = v.Bool("inherit_owner")
	s.ZFSACL = v.Bool("zfs_acl")
	s.ShowDotFiles = v.Bool("show_dot_files")
	s.HideFiles = strings.TrimSpace(v.Get("hide_files"))
	s.VetoFiles = strings.TrimSpace(v.Get("veto_files"))
	s.DeleteVetoFiles = v.Bool("delete_veto_files")
	s.WideLinks = v.Bool("wide_links")
	s.StoreDOSAttrs = v.Bool("store_dos_attributes")
	s.Recycle = v.Bool("recycle")
	s.RecycleRepository = strings.TrimSpace(v.Get("recycle_repository"))
	s.RecycleKeepTree = v.Bool("recycle_keep_tree")
	s.RecycleVersions = v.Bool("recycle_versions")
	s.RecycleTouch = v.Bool("recycle_touch")
	s.RecycleExclude = strings.TrimSpace(v.Get("recycle_exclude"))
	s.Apple = v.Bool("apple")
	s.TimeMachine = v.Bool("time_machine")
	s.TimeMachineMaxSize = strings.TrimSpace(v.Get("time_machine_max_size"))
	s.FruitMetadata = strings.TrimSpace(v.Get("fruit_metadata"))
	s.FruitResource = strings.TrimSpace(v.Get("fruit_resource"))
	s.ShadowCopy = v.Bool("shadow_copy")
	s.ShadowFormat = strings.TrimSpace(v.Get("shadow_format"))
	s.Extra = strings.TrimSpace(v.Get("extra"))
	if v.Has("browseable") {
		b := v.Bool("browseable")
		s.Browseable = &b
	} else {
		s.Browseable = base.Browseable
	}
	if v.Has("available") {
		b := v.Bool("available")
		s.Available = &b
	} else {
		s.Available = base.Available
	}
	return s, nil
}
