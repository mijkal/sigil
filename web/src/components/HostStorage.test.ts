import { describe, it, expect } from 'vitest';
import { mediaLabel } from './HostStorage';
import type { MountInfo } from '../types';

const base: MountInfo = {
  mountpoint: '/', source: '/dev/sda1', fstype: 'ext4', options: 'rw', role: 'system',
  network: false, read_only: false, total: 1, used: 0, avail: 1, state: 'ok',
};

describe('mediaLabel', () => {
  it('names a VM disk virtual even though it reports rotational', () => {
    expect(mediaLabel({ ...base, model: 'QEMU HARDDISK', rotational: true })).toBe('Virtual disk');
    expect(mediaLabel({ ...base, transport: 'virtio' })).toBe('Virtual disk');
  });
  it('distinguishes NVMe, SATA SSD and HDD', () => {
    expect(mediaLabel({ ...base, transport: 'nvme', rotational: false })).toBe('NVMe SSD');
    expect(mediaLabel({ ...base, transport: 'sata', rotational: false })).toBe('SSD');
    expect(mediaLabel({ ...base, transport: 'sata', rotational: true })).toBe('HDD');
  });
  it('prefixes the bus for USB and Apple internal disks', () => {
    expect(mediaLabel({ ...base, transport: 'usb', rotational: true })).toBe('USB HDD');
    expect(mediaLabel({ ...base, transport: 'USB', external: true })).toBe('USB');
    expect(mediaLabel({ ...base, transport: 'Apple Fabric', rotational: false })).toBe('Internal SSD');
  });
  it('is empty when nothing is known', () => {
    expect(mediaLabel(base)).toBe('');
  });
});
