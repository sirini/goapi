package services

import (
	"errors"
	"log"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/pkg/models"
	"github.com/sirini/goapi/pkg/utils"
)

const ipBlockLifetime = 30 * time.Second

var (
	ErrIpBlocked      = errors.New("this network address is blocked by the site administrator")
	ErrIpBlockInvalid = errors.New("invalid network address to block")
	ErrIpBlockWide    = errors.New("the address range is too wide to block")
	ErrIpBlockSelf    = errors.New("you cannot block your own network address")
	ErrIpBlockLimit   = errors.New("too many blocked addresses")
	ErrIpBlockGone    = errors.New("blocked address not found")
)

type IpBlockService interface {
	GetBlocks(current string) (models.IpBlockList, error)
	IsBlocked(peer string) bool
	Remove(uid uint) error
	Save(param models.IpBlockParam, userUid uint, current string) error
}

type blockedRange struct {
	prefix  netip.Prefix
	expires uint64
}

type NuboIpBlockService struct {
	repos  *repositories.Repository
	mu     sync.Mutex
	ranges []blockedRange
	until  time.Time
}

func NewNuboIpBlockService(repos *repositories.Repository) *NuboIpBlockService {
	return &NuboIpBlockService{repos: repos}
}

func (s *NuboIpBlockService) GetBlocks(current string) (models.IpBlockList, error) {
	items, err := s.repos.IpBlock.Find()
	address, parseErr := netip.ParseAddr(current)
	return models.IpBlockList{Items: items, Current: current, Unknown: parseErr != nil || address.IsLoopback()}, err
}

// 요청마다 부르므로 목록은 메모리에 둔다. DB를 읽지 못하면 마지막으로 읽은 목록을 계속 쓴다.
func (s *NuboIpBlockService) load() []blockedRange {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.until) {
		return s.ranges
	}
	s.until = time.Now().Add(ipBlockLifetime)
	items, err := s.repos.IpBlock.Find()
	if err != nil {
		log.Printf("ip block: failed to load blocked addresses: %v", err)
		return s.ranges
	}
	ranges := make([]blockedRange, 0, len(items))
	for _, item := range items {
		if prefix, err := netip.ParsePrefix(item.Address); err == nil {
			ranges = append(ranges, blockedRange{prefix, item.Expires})
		}
	}
	s.ranges = ranges
	return ranges
}

func (s *NuboIpBlockService) forget() {
	s.mu.Lock()
	s.until = time.Time{}
	s.mu.Unlock()
}

func (s *NuboIpBlockService) IsBlocked(peer string) bool {
	ranges := s.load()
	if len(ranges) == 0 {
		return false
	}
	address, err := netip.ParseAddr(peer)
	if err != nil {
		return false
	}
	address = address.Unmap().WithZone("")
	now := uint64(time.Now().UnixMilli())
	for _, item := range ranges {
		if item.prefix.Contains(address) && (item.expires == 0 || item.expires > now) {
			return true
		}
	}
	return false
}

// 203.0.113.7, 203.0.113.0/24, 203.0.113.*를 받는다. IPv6 주소 하나는 그 집 전체(/64)로 넓힌다.
func parseBlockedRange(raw string) (netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if parts := strings.Split(raw, "."); len(parts) == 4 && strings.HasSuffix(raw, ".*") {
		bits := 32
		for index := 3; index >= 0 && parts[index] == "*"; index-- {
			parts[index] = "0"
			bits -= 8
		}
		if address, err := netip.ParseAddr(strings.Join(parts, ".")); err == nil {
			raw = netip.PrefixFrom(address, bits).String()
		}
	}
	prefix, err := netip.ParsePrefix(raw)
	if err != nil {
		address, err := netip.ParseAddr(raw)
		if err != nil || address.Zone() != "" {
			return prefix, ErrIpBlockInvalid
		}
		address = address.Unmap()
		prefix = netip.PrefixFrom(address, address.BitLen())
		if address.Is6() {
			prefix = netip.PrefixFrom(address, models.HomeIpv6Bits)
		}
	}
	prefix = prefix.Masked()
	address := prefix.Addr()
	if address.Is4In6() || address.IsLoopback() || address.IsUnspecified() && prefix.Bits() > models.MinIpv4Bits {
		return prefix, ErrIpBlockInvalid
	}
	if address.Is4() && prefix.Bits() < models.MinIpv4Bits || address.Is6() && prefix.Bits() < models.MinIpv6Bits {
		return prefix, ErrIpBlockWide
	}
	return prefix, nil
}

func (s *NuboIpBlockService) Save(param models.IpBlockParam, userUid uint, current string) error {
	prefix, err := parseBlockedRange(param.Address)
	if err != nil {
		return err
	}
	memo, ok := utils.CleanLine(param.Memo, 100)
	if !ok || param.Days > models.MaxIpBlockDays {
		return ErrIpBlockInvalid
	}
	if address, err := netip.ParseAddr(current); err == nil && prefix.Contains(address.Unmap().WithZone("")) {
		return ErrIpBlockSelf
	}
	items, err := s.repos.IpBlock.Find()
	if err != nil {
		return err
	}
	if len(items) >= models.MaxIpBlocks {
		return ErrIpBlockLimit
	}
	now := time.Now()
	block := models.IpBlock{Address: prefix.String(), Memo: memo, Created: uint64(now.UnixMilli())}
	if param.Days > 0 {
		block.Expires = uint64(now.AddDate(0, 0, int(param.Days)).UnixMilli())
	}
	defer s.forget()
	return s.repos.IpBlock.Save(block, userUid)
}

func (s *NuboIpBlockService) Remove(uid uint) error {
	defer s.forget()
	removed, err := s.repos.IpBlock.Remove(uid)
	if err == nil && !removed {
		err = ErrIpBlockGone
	}
	return err
}
