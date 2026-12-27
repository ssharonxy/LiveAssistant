/* Adapted from Visual Subnet Calculator, dist/js/main.js
https://github.com/ckabalan/visualsubnetcalc/blob/7b26b90a3edc3d382878e3f1644a43d3baf2b718/dist/js/main.js
MIT License

Copyright (c) 2023 Caesar Kabalan

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

*/
window.IPv4 = (() => {
  'use strict';
  function ip2int(ip) {
      return ip.split('.').reduce(function(ipInt, octet) { return (ipInt<<8) + parseInt(octet, 10)}, 0) >>> 0;
  }
  function int2ip (ipInt) {
      return ((ipInt>>>24) + '.' + (ipInt>>16 & 255) + '.' + (ipInt>>8 & 255) + '.' + (ipInt & 255));
  }
  function subnet_last_address(subnet, netSize) {
      return subnet + subnet_addresses(netSize) - 1;
  }
  function subnet_addresses(netSize) {
      return 2**(32-netSize);
  }
  function get_network(networkInput, netSize) {
      let ipInt = ip2int(networkInput)
      netSize = parseInt(netSize)
      for (let i=31-netSize; i>=0; i--) {
          ipInt &= ~ 1<<i;
      }
      return int2ip(ipInt);
  }
  function split_network(networkInput, netSize) {
      let subnets = [networkInput + '/' + (netSize + 1)]
      let newSubnet = ip2int(networkInput) + 2**(32-netSize-1);
      subnets.push(int2ip(newSubnet) + '/' + (netSize + 1))
      return subnets;
  }

  // Require canonical octets before passing input to the arithmetic helpers.
  function range(cidr) {
    const m=/^(\d{1,3}(?:\.\d{1,3}){3})\/(\d{1,2})$/.exec(cidr);
    if(!m || int2ip(ip2int(m[1]))!==m[1] || +m[2]>30 || String(+m[2])!==m[2])return null;
    const bits=+m[2],network=get_network(m[1],bits),lo=ip2int(network);
    const size=subnet_addresses(bits),hi=subnet_last_address(lo,bits);
    const privateBlock=bits>=8&&network.startsWith('10.') ||
      bits>=12&&/^172\.(1[6-9]|2\d|3[01])\./.test(network) ||
      bits>=16&&network.startsWith('192.168.');
    if(!privateBlock)return null;
    return {lo,hi,size,cidr:network+'/'+bits,mask:int2ip(2**32-size)};
  }

  // Decompose a free interval into maximal, aligned blocks. Never walk hosts.
  function blocks(parent,first,last) {
    const result=[];
    function visit(cidr) {
      const [ip,len]=cidr.split('/'),lo=ip2int(ip),hi=subnet_last_address(lo,+len);
      if(hi<first||lo>last)return;
      if(lo>=first&&hi<=last){result.push(cidr);return;}
      for(const child of split_network(ip,+len))visit(child);
    }
    visit(parent);
    return result;
  }
  return {range,blocks,ordinal:ip2int,ipText:int2ip};
})();
